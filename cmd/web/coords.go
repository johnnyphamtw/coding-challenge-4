package main

type provinceCoord struct {
	lat        float64
	lon        float64
	zone       string // "north" | "central" | "south"
	islandNote string
}

// vietnamProvinceCoords holds provincial capital coordinates (lat, lon) for all
// 63 pre-merger provinces of Vietnam, keyed by normalize.Name(province).
var vietnamProvinceCoords = map[string]provinceCoord{
	// 1. Trung du và miền núi phía Bắc (14)
	"hà giang":    {lat: 22.82, lon: 104.98, zone: "north"},
	"cao bằng":    {lat: 22.67, lon: 106.26, zone: "north"},
	"bắc kạn":     {lat: 22.15, lon: 105.83, zone: "north"},
	"tuyên quang": {lat: 21.82, lon: 105.21, zone: "north"},
	"lào cai":     {lat: 22.49, lon: 103.97, zone: "north"},
	"điện biên":   {lat: 21.39, lon: 103.02, zone: "north"},
	"lai châu":    {lat: 22.40, lon: 103.46, zone: "north"},
	"sơn la":      {lat: 21.33, lon: 103.92, zone: "north"},
	"yên bái":     {lat: 21.72, lon: 104.91, zone: "north"},
	"hòa bình":    {lat: 20.82, lon: 105.34, zone: "north"},
	"thái nguyên": {lat: 21.59, lon: 105.85, zone: "north"},
	"lạng sơn":    {lat: 21.85, lon: 106.76, zone: "north"},
	"bắc giang":   {lat: 21.27, lon: 106.19, zone: "north"},
	"phú thọ":     {lat: 21.32, lon: 105.40, zone: "north"},

	// 2. Đồng bằng sông Hồng (11)
	"hà nội":     {lat: 21.03, lon: 105.85, zone: "north"},
	"quảng ninh": {lat: 20.95, lon: 107.07, zone: "north"},
	"vĩnh phúc":  {lat: 21.31, lon: 105.60, zone: "north"},
	"bắc ninh":   {lat: 21.19, lon: 106.08, zone: "north"},
	"hải dương":  {lat: 20.94, lon: 106.31, zone: "north"},
	"hải phòng":  {lat: 20.84, lon: 106.68, zone: "north"},
	"hưng yên":   {lat: 20.65, lon: 106.05, zone: "north"},
	"thái bình":  {lat: 20.45, lon: 106.34, zone: "north"},
	"hà nam":     {lat: 20.54, lon: 105.91, zone: "north"},
	"nam định":   {lat: 20.44, lon: 106.16, zone: "north"},
	"ninh bình":  {lat: 20.25, lon: 105.97, zone: "north"},

	// 3. Bắc Trung Bộ (6)
	"thanh hóa":  {lat: 19.81, lon: 105.79, zone: "central"},
	"nghệ an":    {lat: 18.68, lon: 105.68, zone: "central"},
	"hà tĩnh":    {lat: 18.34, lon: 105.91, zone: "central"},
	"quảng bình": {lat: 17.47, lon: 106.62, zone: "central"},
	"quảng trị":  {lat: 16.82, lon: 107.10, zone: "central"},
	"huế":        {lat: 16.46, lon: 107.59, zone: "central"},

	// 4. Nam Trung Bộ (8)
	"đà nẵng":    {lat: 16.05, lon: 108.21, zone: "central"},
	"quảng nam":  {lat: 15.57, lon: 108.47, zone: "central"},
	"quảng ngãi": {lat: 15.12, lon: 108.80, zone: "central"},
	"bình định":  {lat: 13.78, lon: 109.22, zone: "central"},
	"phú yên":    {lat: 13.10, lon: 109.32, zone: "central"},
	"khánh hòa":  {lat: 12.24, lon: 109.20, zone: "central"},
	"ninh thuận": {lat: 11.56, lon: 108.99, zone: "central"},
	"bình thuận": {lat: 10.93, lon: 108.10, zone: "central"},

	// 5. Tây Nguyên (5)
	"kon tum":  {lat: 14.35, lon: 108.00, zone: "central"},
	"gia lai":  {lat: 13.98, lon: 108.00, zone: "central"},
	"đắk lắk":  {lat: 12.67, lon: 108.04, zone: "central"},
	"đắk nông": {lat: 12.00, lon: 107.69, zone: "central"},
	"lâm đồng": {lat: 11.94, lon: 108.46, zone: "central"},

	// 6. Đông Nam Bộ (6)
	"bình phước":       {lat: 11.53, lon: 106.90, zone: "south"},
	"tây ninh":         {lat: 11.31, lon: 106.10, zone: "south"},
	"bình dương":       {lat: 11.00, lon: 106.65, zone: "south"},
	"đồng nai":         {lat: 10.95, lon: 107.00, zone: "south"},
	"bà rịa - vũng tàu": {lat: 10.41, lon: 107.14, zone: "south"},
	"hồ chí minh":      {lat: 10.78, lon: 106.70, zone: "south"},

	// 7. Đồng bằng sông Cửu Long (13)
	"long an":    {lat: 10.54, lon: 106.41, zone: "south"},
	"tiền giang": {lat: 10.36, lon: 106.36, zone: "south"},
	"bến tre":    {lat: 10.24, lon: 106.38, zone: "south"},
	"trà vinh":   {lat: 9.93, lon: 106.35, zone: "south"},
	"vĩnh long":  {lat: 10.25, lon: 105.97, zone: "south"},
	"đồng tháp":  {lat: 10.46, lon: 105.63, zone: "south"},
	"an giang":   {lat: 10.39, lon: 105.44, zone: "south"},
	"kiên giang": {lat: 10.01, lon: 105.08, zone: "south"},
	"cần thơ":    {lat: 10.05, lon: 105.75, zone: "south"},
	"hậu giang":  {lat: 9.78, lon: 105.47, zone: "south"},
	"sóc trăng":  {lat: 9.60, lon: 105.97, zone: "south"},
	"bạc liêu":   {lat: 9.29, lon: 105.72, zone: "south"},
	"cà mau":     {lat: 9.18, lon: 105.15, zone: "south"},
}
