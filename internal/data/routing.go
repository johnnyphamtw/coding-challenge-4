package data

import (
	"container/heap"
	"sort"

	"mini-delivery/internal/models"
)

// Precompute builds the read-only all-pairs shortest path and next-hop matrices
// using Floyd-Warshall in O(V^3) time. Safe for concurrent reads once computed.
func (rg *RoadGraph) Precompute() {
	if rg == nil {
		return
	}
	const inf = int(^uint(0)>>1) / 4

	nodeSet := make(map[string]struct{}, len(rg.Adj))
	for u, edges := range rg.Adj {
		nodeSet[u] = struct{}{}
		for _, e := range edges {
			nodeSet[e.To] = struct{}{}
		}
	}

	names := make([]string, 0, len(nodeSet))
	for name := range nodeSet {
		names = append(names, name)
	}
	sort.Strings(names)

	n := len(names)
	idx := make(map[string]int, n)
	for i, name := range names {
		idx[name] = i
	}

	dist := make([]int, n*n)
	next := make([]int, n*n)
	hopKM := make([]int, n*n)
	for i := range dist {
		dist[i] = inf
		next[i] = -1
		hopKM[i] = -1
	}
	for i := 0; i < n; i++ {
		dist[i*n+i] = 0
		next[i*n+i] = i
		hopKM[i*n+i] = 0
	}

	for uName, edges := range rg.Adj {
		u := idx[uName]
		for _, e := range edges {
			v := idx[e.To]
			cell := u*n + v
			if e.Dist < dist[cell] {
				dist[cell] = e.Dist
				next[cell] = v
			}
			if hopKM[cell] == -1 || e.Dist < hopKM[cell] {
				hopKM[cell] = e.Dist
			}
		}
	}

	for k := 0; k < n; k++ {
		kRow := k * n
		for i := 0; i < n; i++ {
			ik := dist[i*n+k]
			if ik == inf {
				continue
			}
			iRow := i * n
			for j := 0; j < n; j++ {
				kj := dist[kRow+j]
				if kj == inf {
					continue
				}
				if cand := ik + kj; cand < dist[iRow+j] {
					dist[iRow+j] = cand
					next[iRow+j] = next[iRow+k]
				}
			}
		}
	}

	for i := range dist {
		if dist[i] == inf {
			dist[i] = -1
		}
	}

	rg.apspN = n
	rg.nodeIndex = idx
	rg.nodeNames = names
	rg.apspDist = dist
	rg.apspNext = next
	rg.apspHopKM = hopKM
	rg.apspReady = true
}

// ShortestPath returns the shortest distance between two depots (normalized names).
// Returns -1 if no route exists. Same depot = 0 km (even if unlisted in roads.json).
// Uses the precomputed O(1) lock-free Floyd-Warshall matrix when available,
// falling back to lazy memoized Dijkstra for manually constructed graphs.
func (rg *RoadGraph) ShortestPath(depotA, depotB string) int {
	if depotA == depotB {
		return 0
	}
	if rg.apspReady {
		i, okA := rg.nodeIndex[depotA]
		j, okB := rg.nodeIndex[depotB]
		if !okA || !okB {
			return -1
		}
		return rg.apspDist[i*rg.apspN+j]
	}
	key := cacheKey(depotA, depotB)
	if rg.Cache == nil {
		rg.Cache = make(map[string]int)
	}
	if dist, ok := rg.Cache[key]; ok {
		return dist
	}
	dist := rg.dijkstra(depotA, depotB)
	rg.Cache[key] = dist
	return dist
}

func cacheKey(a, b string) string {
	if a > b {
		a, b = b, a
	}
	return a + "|" + b
}

// DetermineVehicle returns vehicle based on distance and config
func DetermineVehicle(distanceKM, motorbikeMaxKM int) models.Vehicle {
	if distanceKM <= motorbikeMaxKM {
		return models.VehicleMotorbike
	}
	return models.VehicleTruck
}

// ExtraDays returns additional transit days for distance
func ExtraDays(distanceKM, extraDayKM int) int {
	if extraDayKM <= 0 {
		return 0
	}
	return distanceKM / extraDayKM
}

// --- Dijkstra implementation ---

type pqItem struct {
	node string
	dist int
	idx  int
}

type priorityQueue []*pqItem

func (pq priorityQueue) Len() int           { return len(pq) }
func (pq priorityQueue) Less(i, j int) bool { return pq[i].dist < pq[j].dist }
func (pq priorityQueue) Swap(i, j int) {
	pq[i], pq[j] = pq[j], pq[i]
	pq[i].idx = i
	pq[j].idx = j
}
func (pq *priorityQueue) Push(x interface{}) {
	item := x.(*pqItem)
	item.idx = len(*pq)
	*pq = append(*pq, item)
}
func (pq *priorityQueue) Pop() interface{} {
	old := *pq
	n := len(old)
	item := old[n-1]
	old[n-1] = nil
	*pq = old[:n-1]
	return item
}

func (rg *RoadGraph) dijkstra(start, end string) int {
	// If start has no edges, no route possible
	if _, ok := rg.Adj[start]; !ok {
		return -1
	}

	dist := make(map[string]int)
	dist[start] = 0

	pq := &priorityQueue{}
	heap.Init(pq)
	heap.Push(pq, &pqItem{node: start, dist: 0})

	for pq.Len() > 0 {
		curr := heap.Pop(pq).(*pqItem)

		if curr.node == end {
			return curr.dist
		}

		if d, ok := dist[curr.node]; ok && curr.dist > d {
			continue // stale
		}

		for _, edge := range rg.Adj[curr.node] {
			newDist := curr.dist + edge.Dist
			if d, ok := dist[edge.To]; !ok || newDist < d {
				dist[edge.To] = newDist
				heap.Push(pq, &pqItem{node: edge.To, dist: newDist})
			}
		}
	}

	return -1 // no route found
}

// RouteHop represents one directed edge along a computed shortest path
type RouteHop struct {
	From string `json:"from"`
	To   string `json:"to"`
	KM   int    `json:"km"`
}

// DirectDistance returns the direct single-edge distance between depotA and depotB,
// or -1 if no direct road edge exists.
func (rg *RoadGraph) DirectDistance(depotA, depotB string) int {
	if depotA == depotB {
		return 0
	}
	best := -1
	for _, e := range rg.Adj[depotA] {
		if e.To == depotB && (best == -1 || e.Dist < best) {
			best = e.Dist
		}
	}
	return best
}

// ShortestPathWithRoute returns (distanceKM, pathNodes, hops).
// Uses the precomputed O(hops) next-hop matrix when available, falling back to Dijkstra.
// Returns (-1, nil, nil) if unreachable. Same depot returns (0, [depotA], nil).
func (rg *RoadGraph) ShortestPathWithRoute(start, end string) (int, []string, []RouteHop) {
	if start == end {
		return 0, []string{start}, nil
	}
	if rg.apspReady {
		i, okA := rg.nodeIndex[start]
		j, okB := rg.nodeIndex[end]
		if !okA || !okB {
			return -1, nil, nil
		}
		n := rg.apspN
		dist := rg.apspDist[i*n+j]
		if dist < 0 {
			return -1, nil, nil
		}
		nodes := []string{rg.nodeNames[i]}
		var hops []RouteHop
		cur := i
		for steps := 0; cur != j && steps < n; steps++ {
			nxt := rg.apspNext[cur*n+j]
			if nxt < 0 {
				return -1, nil, nil
			}
			hops = append(hops, RouteHop{
				From: rg.nodeNames[cur],
				To:   rg.nodeNames[nxt],
				KM:   rg.apspHopKM[cur*n+nxt],
			})
			nodes = append(nodes, rg.nodeNames[nxt])
			cur = nxt
		}
		return dist, nodes, hops
	}
	if _, ok := rg.Adj[start]; !ok {
		return -1, nil, nil
	}

	dist := make(map[string]int)
	prev := make(map[string]string)
	prevDist := make(map[string]int)
	dist[start] = 0

	pq := &priorityQueue{}
	heap.Init(pq)
	heap.Push(pq, &pqItem{node: start, dist: 0})

	for pq.Len() > 0 {
		curr := heap.Pop(pq).(*pqItem)

		if curr.node == end {
			// Reconstruct path from end back to start
			var revNodes []string
			var revHops []RouteHop
			for cur := end; cur != start; cur = prev[cur] {
				revNodes = append(revNodes, cur)
				revHops = append(revHops, RouteHop{
					From: prev[cur],
					To:   cur,
					KM:   prevDist[cur],
				})
			}
			revNodes = append(revNodes, start)

			nodes := make([]string, len(revNodes))
			for i := range revNodes {
				nodes[i] = revNodes[len(revNodes)-1-i]
			}
			hops := make([]RouteHop, len(revHops))
			for i := range revHops {
				hops[i] = revHops[len(revHops)-1-i]
			}
			return curr.dist, nodes, hops
		}

		if d, ok := dist[curr.node]; ok && curr.dist > d {
			continue
		}

		for _, edge := range rg.Adj[curr.node] {
			newDist := curr.dist + edge.Dist
			if d, ok := dist[edge.To]; !ok || newDist < d {
				dist[edge.To] = newDist
				prev[edge.To] = curr.node
				prevDist[edge.To] = edge.Dist
				heap.Push(pq, &pqItem{node: edge.To, dist: newDist})
			}
		}
	}

	return -1, nil, nil
}
