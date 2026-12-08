package main

import (
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type ProvinceSeed struct {
	Name       string
	Region     string
	Zone       string // "north" | "central" | "south"
	Lat        float64
	Lon        float64
	NewProv    string // Post-merger province (Resolution 202/2025/QH15, effective 2025-07-01)
	PreCapKG   int    // Pre-merger daily provincial motorbike hub capacity (kg)
	OldDist    string // Canonical capital district (pre-merger)
	OldWard    string // Canonical capital ward (pre-merger)
	NewWard    string // Canonical post-merger ward (unique within NewProv)
}

type EdgeSeed struct {
	From     string
	To       string
	StaticKM int // Researched highway distance fallback (km)
}

type ExtraMappingRow struct {
	OldProv string
	OldDist string
	OldWard string
	NewProv string
	NewWard string
}

var regionalHubCapsKG = map[string]int{
	"Trung du và miền núi phía Bắc": 180,
	"Đồng bằng sông Hồng":           250,
	"Bắc Trung Bộ":                  180,
	"Nam Trung Bộ":                  180,
	"Tây Nguyên":                    150,
	"Đông Nam Bộ":                   250,
	"Đồng bằng sông Cửu Long":       200,
}

// All 63 pre-merger provinces of Vietnam with provincial capital coordinates,
// 7 socio-economic regions, and exact Resolution 202/2025/QH15 63->34 merger mapping.
var provinces = []ProvinceSeed{
	// 1. Trung du và miền núi phía Bắc (14)
	{Name: "Hà Giang", Region: "Trung du và miền núi phía Bắc", Zone: "north", Lat: 22.8233, Lon: 104.9836, NewProv: "Tuyên Quang", PreCapKG: 30, OldDist: "Hà Giang", OldWard: "Nguyễn Trãi", NewWard: "Hà Giang"},
	{Name: "Cao Bằng", Region: "Trung du và miền núi phía Bắc", Zone: "north", Lat: 22.6657, Lon: 106.2579, NewProv: "Cao Bằng", PreCapKG: 30, OldDist: "Cao Bằng", OldWard: "Hợp Giang", NewWard: "Cao Bằng"},
	{Name: "Bắc Kạn", Region: "Trung du và miền núi phía Bắc", Zone: "north", Lat: 22.1470, Lon: 105.8348, NewProv: "Thái Nguyên", PreCapKG: 30, OldDist: "Bắc Kạn", OldWard: "Đức Xuân", NewWard: "Bắc Kạn"},
	{Name: "Tuyên Quang", Region: "Trung du và miền núi phía Bắc", Zone: "north", Lat: 21.8236, Lon: 105.2142, NewProv: "Tuyên Quang", PreCapKG: 35, OldDist: "Tuyên Quang", OldWard: "Minh Xuân", NewWard: "Tuyên Quang"},
	{Name: "Lào Cai", Region: "Trung du và miền núi phía Bắc", Zone: "north", Lat: 22.4856, Lon: 103.9707, NewProv: "Lào Cai", PreCapKG: 40, OldDist: "Lào Cai", OldWard: "Cốc Lếu", NewWard: "Lào Cai"},
	{Name: "Điện Biên", Region: "Trung du và miền núi phía Bắc", Zone: "north", Lat: 21.3860, Lon: 103.0230, NewProv: "Điện Biên", PreCapKG: 30, OldDist: "Điện Biên Phủ", OldWard: "Mường Thanh", NewWard: "Điện Biên Phủ"},
	{Name: "Lai Châu", Region: "Trung du và miền núi phía Bắc", Zone: "north", Lat: 22.3964, Lon: 103.4582, NewProv: "Lai Châu", PreCapKG: 30, OldDist: "Lai Châu", OldWard: "Tân Phong", NewWard: "Lai Châu"},
	{Name: "Sơn La", Region: "Trung du và miền núi phía Bắc", Zone: "north", Lat: 21.3256, Lon: 103.9188, NewProv: "Sơn La", PreCapKG: 35, OldDist: "Sơn La", OldWard: "Chiềng Lề", NewWard: "Sơn La"},
	{Name: "Yên Bái", Region: "Trung du và miền núi phía Bắc", Zone: "north", Lat: 21.7229, Lon: 104.9113, NewProv: "Lào Cai", PreCapKG: 35, OldDist: "Yên Bái", OldWard: "Đồng Tâm", NewWard: "Yên Bái"},
	{Name: "Hòa Bình", Region: "Trung du và miền núi phía Bắc", Zone: "north", Lat: 20.8172, Lon: 105.3376, NewProv: "Phú Thọ", PreCapKG: 35, OldDist: "Hòa Bình", OldWard: "Phương Lâm", NewWard: "Hòa Bình"},
	{Name: "Thái Nguyên", Region: "Trung du và miền núi phía Bắc", Zone: "north", Lat: 21.5942, Lon: 105.8482, NewProv: "Thái Nguyên", PreCapKG: 45, OldDist: "Thái Nguyên", OldWard: "Hoàng Văn Thụ", NewWard: "Thái Nguyên"},
	{Name: "Lạng Sơn", Region: "Trung du và miền núi phía Bắc", Zone: "north", Lat: 21.8537, Lon: 106.7615, NewProv: "Lạng Sơn", PreCapKG: 40, OldDist: "Lạng Sơn", OldWard: "Vĩnh Trại", NewWard: "Lạng Sơn"},
	{Name: "Bắc Giang", Region: "Trung du và miền núi phía Bắc", Zone: "north", Lat: 21.2731, Lon: 106.1946, NewProv: "Bắc Ninh", PreCapKG: 45, OldDist: "Bắc Giang", OldWard: "Hoàng Văn Thụ", NewWard: "Bắc Giang"},
	{Name: "Phú Thọ", Region: "Trung du và miền núi phía Bắc", Zone: "north", Lat: 21.3227, Lon: 105.4020, NewProv: "Phú Thọ", PreCapKG: 45, OldDist: "Việt Trì", OldWard: "Gia Cẩm", NewWard: "Việt Trì"},

	// 2. Đồng bằng sông Hồng (11)
	{Name: "Hà Nội", Region: "Đồng bằng sông Hồng", Zone: "north", Lat: 21.0285, Lon: 105.8542, NewProv: "Hà Nội", PreCapKG: 100, OldDist: "Hoàn Kiếm", OldWard: "Hàng Bạc", NewWard: "Hoàn Kiếm"},
	{Name: "Quảng Ninh", Region: "Đồng bằng sông Hồng", Zone: "north", Lat: 20.9505, Lon: 107.0734, NewProv: "Quảng Ninh", PreCapKG: 50, OldDist: "Hạ Long", OldWard: "Bạch Đằng", NewWard: "Hạ Long"},
	{Name: "Vĩnh Phúc", Region: "Đồng bằng sông Hồng", Zone: "north", Lat: 21.3089, Lon: 105.6049, NewProv: "Phú Thọ", PreCapKG: 45, OldDist: "Vĩnh Yên", OldWard: "Liên Bảo", NewWard: "Vĩnh Yên"},
	{Name: "Bắc Ninh", Region: "Đồng bằng sông Hồng", Zone: "north", Lat: 21.1861, Lon: 106.0763, NewProv: "Bắc Ninh", PreCapKG: 45, OldDist: "Bắc Ninh", OldWard: "Vũ Ninh", NewWard: "Bắc Ninh"},
	{Name: "Hải Dương", Region: "Đồng bằng sông Hồng", Zone: "north", Lat: 20.9373, Lon: 106.3146, NewProv: "Hải Phòng", PreCapKG: 45, OldDist: "Hải Dương", OldWard: "Trần Hưng Đạo", NewWard: "Hải Dương"},
	{Name: "Hải Phòng", Region: "Đồng bằng sông Hồng", Zone: "north", Lat: 20.8449, Lon: 106.6881, NewProv: "Hải Phòng", PreCapKG: 60, OldDist: "Hồng Bàng", OldWard: "Hoàng Văn Thụ", NewWard: "Hồng Bàng"},
	{Name: "Hưng Yên", Region: "Đồng bằng sông Hồng", Zone: "north", Lat: 20.6464, Lon: 106.0511, NewProv: "Hưng Yên", PreCapKG: 45, OldDist: "Hưng Yên", OldWard: "Hiến Nam", NewWard: "Hưng Yên"},
	{Name: "Thái Bình", Region: "Đồng bằng sông Hồng", Zone: "north", Lat: 20.4463, Lon: 106.3366, NewProv: "Hưng Yên", PreCapKG: 40, OldDist: "Thái Bình", OldWard: "Lê Hồng Phong", NewWard: "Thái Bình"},
	{Name: "Hà Nam", Region: "Đồng bằng sông Hồng", Zone: "north", Lat: 20.5411, Lon: 105.9139, NewProv: "Ninh Bình", PreCapKG: 40, OldDist: "Phủ Lý", OldWard: "Minh Khai", NewWard: "Phủ Lý"},
	{Name: "Nam Định", Region: "Đồng bằng sông Hồng", Zone: "north", Lat: 20.4388, Lon: 106.1621, NewProv: "Ninh Bình", PreCapKG: 45, OldDist: "Nam Định", OldWard: "Vị Xuyên", NewWard: "Nam Định"},
	{Name: "Ninh Bình", Region: "Đồng bằng sông Hồng", Zone: "north", Lat: 20.2506, Lon: 105.9745, NewProv: "Ninh Bình", PreCapKG: 45, OldDist: "Ninh Bình", OldWard: "Đông Thành", NewWard: "Hoa Lư"},

	// 3. Bắc Trung Bộ (6)
	{Name: "Thanh Hóa", Region: "Bắc Trung Bộ", Zone: "central", Lat: 19.8067, Lon: 105.7852, NewProv: "Thanh Hóa", PreCapKG: 50, OldDist: "Thanh Hóa", OldWard: "Lam Sơn", NewWard: "Thanh Hóa"},
	{Name: "Nghệ An", Region: "Bắc Trung Bộ", Zone: "central", Lat: 18.6796, Lon: 105.6813, NewProv: "Nghệ An", PreCapKG: 50, OldDist: "Vinh", OldWard: "Trường Thi", NewWard: "Vinh"},
	{Name: "Hà Tĩnh", Region: "Bắc Trung Bộ", Zone: "central", Lat: 18.3428, Lon: 105.9057, NewProv: "Hà Tĩnh", PreCapKG: 40, OldDist: "Hà Tĩnh", OldWard: "Bắc Hà", NewWard: "Hà Tĩnh"},
	{Name: "Quảng Bình", Region: "Bắc Trung Bộ", Zone: "central", Lat: 17.4689, Lon: 106.6223, NewProv: "Quảng Trị", PreCapKG: 40, OldDist: "Đồng Hới", OldWard: "Hải Thành", NewWard: "Đồng Hới"},
	{Name: "Quảng Trị", Region: "Bắc Trung Bộ", Zone: "central", Lat: 16.8163, Lon: 107.1003, NewProv: "Quảng Trị", PreCapKG: 40, OldDist: "Đông Hà", OldWard: "Phường 1", NewWard: "Đông Hà"},
	{Name: "Huế", Region: "Bắc Trung Bộ", Zone: "central", Lat: 16.4637, Lon: 107.5909, NewProv: "Huế", PreCapKG: 55, OldDist: "Thuận Hóa", OldWard: "Phú Hội", NewWard: "Thuận Hóa"},

	// 4. Nam Trung Bộ (8)
	{Name: "Đà Nẵng", Region: "Nam Trung Bộ", Zone: "central", Lat: 16.0544, Lon: 108.2022, NewProv: "Đà Nẵng", PreCapKG: 65, OldDist: "Hải Châu", OldWard: "Hải Châu 1", NewWard: "Hải Châu"},
	{Name: "Quảng Nam", Region: "Nam Trung Bộ", Zone: "central", Lat: 15.5736, Lon: 108.4740, NewProv: "Đà Nẵng", PreCapKG: 45, OldDist: "Tam Kỳ", OldWard: "An Xuân", NewWard: "Tam Kỳ"},
	{Name: "Quảng Ngãi", Region: "Nam Trung Bộ", Zone: "central", Lat: 15.1214, Lon: 108.8044, NewProv: "Quảng Ngãi", PreCapKG: 45, OldDist: "Quảng Ngãi", OldWard: "Chánh Lộ", NewWard: "Quảng Ngãi"},
	{Name: "Bình Định", Region: "Nam Trung Bộ", Zone: "central", Lat: 13.7830, Lon: 109.2197, NewProv: "Gia Lai", PreCapKG: 45, OldDist: "Quy Nhơn", OldWard: "Lê Hồng Phong", NewWard: "Quy Nhơn"},
	{Name: "Phú Yên", Region: "Nam Trung Bộ", Zone: "central", Lat: 13.0955, Lon: 109.3209, NewProv: "Đắk Lắk", PreCapKG: 40, OldDist: "Tuy Hòa", OldWard: "Phường 1", NewWard: "Tuy Hòa"},
	{Name: "Khánh Hòa", Region: "Nam Trung Bộ", Zone: "central", Lat: 12.2388, Lon: 109.1967, NewProv: "Khánh Hòa", PreCapKG: 55, OldDist: "Nha Trang", OldWard: "Lộc Thọ", NewWard: "Nha Trang"},
	{Name: "Ninh Thuận", Region: "Nam Trung Bộ", Zone: "central", Lat: 11.5643, Lon: 108.9886, NewProv: "Khánh Hòa", PreCapKG: 35, OldDist: "Phan Rang - Tháp Chàm", OldWard: "Mỹ Bình", NewWard: "Phan Rang"},
	{Name: "Bình Thuận", Region: "Nam Trung Bộ", Zone: "central", Lat: 10.9289, Lon: 108.1021, NewProv: "Lâm Đồng", PreCapKG: 45, OldDist: "Phan Thiết", OldWard: "Bình Hưng", NewWard: "Phan Thiết"},

	// 5. Tây Nguyên (5)
	{Name: "Kon Tum", Region: "Tây Nguyên", Zone: "central", Lat: 14.3497, Lon: 108.0005, NewProv: "Quảng Ngãi", PreCapKG: 35, OldDist: "Kon Tum", OldWard: "Quyết Thắng", NewWard: "Kon Tum"},
	{Name: "Gia Lai", Region: "Tây Nguyên", Zone: "central", Lat: 13.9833, Lon: 108.0000, NewProv: "Gia Lai", PreCapKG: 40, OldDist: "Pleiku", OldWard: "Hoa Lư", NewWard: "Pleiku"},
	{Name: "Đắk Lắk", Region: "Tây Nguyên", Zone: "central", Lat: 12.6667, Lon: 108.0378, NewProv: "Đắk Lắk", PreCapKG: 45, OldDist: "Buôn Ma Thuột", OldWard: "Tân Lợi", NewWard: "Buôn Ma Thuột"},
	{Name: "Đắk Nông", Region: "Tây Nguyên", Zone: "central", Lat: 12.0033, Lon: 107.6876, NewProv: "Lâm Đồng", PreCapKG: 35, OldDist: "Gia Nghĩa", OldWard: "Nghĩa Thành", NewWard: "Gia Nghĩa"},
	{Name: "Lâm Đồng", Region: "Tây Nguyên", Zone: "central", Lat: 11.9404, Lon: 108.4583, NewProv: "Lâm Đồng", PreCapKG: 45, OldDist: "Đà Lạt", OldWard: "Phường 1", NewWard: "Đà Lạt"},

	// 6. Đông Nam Bộ (6)
	{Name: "Bình Phước", Region: "Đông Nam Bộ", Zone: "south", Lat: 11.5350, Lon: 106.8990, NewProv: "Đồng Nai", PreCapKG: 40, OldDist: "Đồng Xoài", OldWard: "Tân Phú", NewWard: "Bình Phước"},
	{Name: "Tây Ninh", Region: "Đông Nam Bộ", Zone: "south", Lat: 11.3100, Lon: 106.0983, NewProv: "Tây Ninh", PreCapKG: 45, OldDist: "Tây Ninh", OldWard: "Phường 3", NewWard: "Tây Ninh"},
	{Name: "Bình Dương", Region: "Đông Nam Bộ", Zone: "south", Lat: 10.9804, Lon: 106.6519, NewProv: "Hồ Chí Minh", PreCapKG: 50, OldDist: "Thủ Dầu Một", OldWard: "Phú Cường", NewWard: "Thủ Dầu Một"},
	{Name: "Đồng Nai", Region: "Đông Nam Bộ", Zone: "south", Lat: 10.9574, Lon: 106.8427, NewProv: "Đồng Nai", PreCapKG: 60, OldDist: "Biên Hòa", OldWard: "Trấn Biên", NewWard: "Trấn Biên"},
	{Name: "Bà Rịa - Vũng Tàu", Region: "Đông Nam Bộ", Zone: "south", Lat: 10.4114, Lon: 107.1362, NewProv: "Hồ Chí Minh", PreCapKG: 50, OldDist: "Vũng Tàu", OldWard: "Thắng Tam", NewWard: "Vũng Tàu"},
	{Name: "Hồ Chí Minh", Region: "Đông Nam Bộ", Zone: "south", Lat: 10.7769, Lon: 106.7009, NewProv: "Hồ Chí Minh", PreCapKG: 100, OldDist: "Quận 1", OldWard: "Bến Nghé", NewWard: "Sài Gòn"},

	// 7. Đồng bằng sông Cửu Long (13)
	{Name: "Long An", Region: "Đồng bằng sông Cửu Long", Zone: "south", Lat: 10.5359, Lon: 106.4137, NewProv: "Tây Ninh", PreCapKG: 45, OldDist: "Tân An", OldWard: "Phường 2", NewWard: "Tân An"},
	{Name: "Tiền Giang", Region: "Đồng bằng sông Cửu Long", Zone: "south", Lat: 10.3600, Lon: 106.3600, NewProv: "Đồng Tháp", PreCapKG: 45, OldDist: "Mỹ Tho", OldWard: "Phường 1", NewWard: "Mỹ Tho"},
	{Name: "Bến Tre", Region: "Đồng bằng sông Cửu Long", Zone: "south", Lat: 10.2433, Lon: 106.3756, NewProv: "Vĩnh Long", PreCapKG: 40, OldDist: "Bến Tre", OldWard: "An Hội", NewWard: "Bến Tre"},
	{Name: "Trà Vinh", Region: "Đồng bằng sông Cửu Long", Zone: "south", Lat: 9.9347, Lon: 106.3453, NewProv: "Vĩnh Long", PreCapKG: 35, OldDist: "Trà Vinh", OldWard: "Phường 1", NewWard: "Trà Vinh"},
	{Name: "Vĩnh Long", Region: "Đồng bằng sông Cửu Long", Zone: "south", Lat: 10.2537, Lon: 105.9722, NewProv: "Vĩnh Long", PreCapKG: 45, OldDist: "Vĩnh Long", OldWard: "Phường 1", NewWard: "Vĩnh Long"},
	{Name: "Đồng Tháp", Region: "Đồng bằng sông Cửu Long", Zone: "south", Lat: 10.4592, Lon: 105.6329, NewProv: "Đồng Tháp", PreCapKG: 45, OldDist: "Cao Lãnh", OldWard: "Phường 1", NewWard: "Cao Lãnh"},
	{Name: "An Giang", Region: "Đồng bằng sông Cửu Long", Zone: "south", Lat: 10.3864, Lon: 105.4352, NewProv: "An Giang", PreCapKG: 50, OldDist: "Long Xuyên", OldWard: "Mỹ Bình", NewWard: "Long Xuyên"},
	{Name: "Kiên Giang", Region: "Đồng bằng sông Cửu Long", Zone: "south", Lat: 10.0125, Lon: 105.0809, NewProv: "An Giang", PreCapKG: 45, OldDist: "Rạch Giá", OldWard: "Vĩnh Thanh Vân", NewWard: "Rạch Giá"},
	{Name: "Cần Thơ", Region: "Đồng bằng sông Cửu Long", Zone: "south", Lat: 10.0452, Lon: 105.7469, NewProv: "Cần Thơ", PreCapKG: 65, OldDist: "Ninh Kiều", OldWard: "Tân An", NewWard: "Ninh Kiều"},
	{Name: "Hậu Giang", Region: "Đồng bằng sông Cửu Long", Zone: "south", Lat: 9.7845, Lon: 105.4701, NewProv: "Cần Thơ", PreCapKG: 35, OldDist: "Vị Thanh", OldWard: "Phường 1", NewWard: "Vị Thanh"},
	{Name: "Sóc Trăng", Region: "Đồng bằng sông Cửu Long", Zone: "south", Lat: 9.6025, Lon: 105.9739, NewProv: "Cần Thơ", PreCapKG: 40, OldDist: "Sóc Trăng", OldWard: "Phường 1", NewWard: "Sóc Trăng"},
	{Name: "Bạc Liêu", Region: "Đồng bằng sông Cửu Long", Zone: "south", Lat: 9.2940, Lon: 105.7216, NewProv: "Cà Mau", PreCapKG: 35, OldDist: "Bạc Liêu", OldWard: "Phường 1", NewWard: "Bạc Liêu"},
	{Name: "Cà Mau", Region: "Đồng bằng sông Cửu Long", Zone: "south", Lat: 9.1768, Lon: 105.1524, NewProv: "Cà Mau", PreCapKG: 40, OldDist: "Cà Mau", OldWard: "Phường 1", NewWard: "Cà Mau"},
}

// Preserve familiar worked-example wards in data-vn/mapping.csv so sample orders also work smoothly.
var extraMappingRows = []ExtraMappingRow{
	{OldProv: "Bình Dương", OldDist: "Thủ Dầu Một", OldWard: "Hiệp Thành", NewProv: "Hồ Chí Minh", NewWard: "Thủ Dầu Một"},
	{OldProv: "Bình Dương", OldDist: "Thuận An", OldWard: "Lái Thiêu", NewProv: "Hồ Chí Minh", NewWard: "Thuận An"},
	{OldProv: "Hồ Chí Minh", OldDist: "Quận 1", OldWard: "Bến Thành", NewProv: "Hồ Chí Minh", NewWard: "Bến Thành"},
	{OldProv: "Hồ Chí Minh", OldDist: "Quận 3", OldWard: "Phường 1", NewProv: "Hồ Chí Minh", NewWard: "Quận 3"},
	{OldProv: "Hồ Chí Minh", OldDist: "Quận 7", OldWard: "Tân Phong", NewProv: "Hồ Chí Minh", NewWard: "Tân Phong"},
	{OldProv: "Hồ Chí Minh", OldDist: "Quận 7", OldWard: "Tân Quy", NewProv: "Hồ Chí Minh", NewWard: "Tân Phong"},
	{OldProv: "Đồng Nai", OldDist: "Biên Hòa", OldWard: "Tam Hiệp", NewProv: "Đồng Nai", NewWard: "Trấn Biên"},
	{OldProv: "Quảng Nam", OldDist: "Hội An", OldWard: "Minh An", NewProv: "Đà Nẵng", NewWard: "Hội An"},
}

// Sparse national road topology (~142 inter-provincial highway & expressway corridors).
// StaticKM provides researched fallback distances when running offline; in -source osrm mode,
// real OpenStreetMap driving distances are queried via OSRM and verified against the full 63x63 matrix.
var baseRoadTopology = []EdgeSeed{
	// --- Northwest & Northeast Mountains ---
	{From: "Lai Châu", To: "Lào Cai", StaticKM: 105},
	{From: "Lai Châu", To: "Điện Biên", StaticKM: 200},
	{From: "Lai Châu", To: "Sơn La", StaticKM: 240},
	{From: "Điện Biên", To: "Sơn La", StaticKM: 155},
	{From: "Sơn La", To: "Yên Bái", StaticKM: 195},
	{From: "Sơn La", To: "Hòa Bình", StaticKM: 225},
	{From: "Sơn La", To: "Phú Thọ", StaticKM: 235},
	{From: "Lào Cai", To: "Yên Bái", StaticKM: 150},
	{From: "Lào Cai", To: "Hà Giang", StaticKM: 200},
	{From: "Hà Giang", To: "Tuyên Quang", StaticKM: 155},
	{From: "Hà Giang", To: "Cao Bằng", StaticKM: 245},
	{From: "Hà Giang", To: "Bắc Kạn", StaticKM: 218},
	{From: "Hà Giang", To: "Yên Bái", StaticKM: 195},
	{From: "Lào Cai", To: "Sơn La", StaticKM: 246},
	{From: "Cao Bằng", To: "Bắc Kạn", StaticKM: 115},
	{From: "Cao Bằng", To: "Lạng Sơn", StaticKM: 130},
	{From: "Bắc Kạn", To: "Thái Nguyên", StaticKM: 85},
	{From: "Bắc Kạn", To: "Tuyên Quang", StaticKM: 115},
	{From: "Bắc Kạn", To: "Lạng Sơn", StaticKM: 145},
	{From: "Tuyên Quang", To: "Yên Bái", StaticKM: 55},
	{From: "Tuyên Quang", To: "Phú Thọ", StaticKM: 75},
	{From: "Tuyên Quang", To: "Vĩnh Phúc", StaticKM: 85},
	{From: "Tuyên Quang", To: "Thái Nguyên", StaticKM: 85},
	{From: "Tuyên Quang", To: "Hòa Bình", StaticKM: 134},
	{From: "Yên Bái", To: "Phú Thọ", StaticKM: 80},
	{From: "Yên Bái", To: "Hòa Bình", StaticKM: 140},
	{From: "Phú Thọ", To: "Vĩnh Phúc", StaticKM: 25},
	{From: "Phú Thọ", To: "Hòa Bình", StaticKM: 85},
	{From: "Phú Thọ", To: "Hà Nội", StaticKM: 80},
	{From: "Vĩnh Phúc", To: "Hà Nội", StaticKM: 55},
	{From: "Vĩnh Phúc", To: "Hòa Bình", StaticKM: 78},
	{From: "Vĩnh Phúc", To: "Bắc Ninh", StaticKM: 58},
	{From: "Vĩnh Phúc", To: "Thái Nguyên", StaticKM: 60},
	{From: "Thái Nguyên", To: "Hà Nội", StaticKM: 75},
	{From: "Thái Nguyên", To: "Bắc Ninh", StaticKM: 65},
	{From: "Thái Nguyên", To: "Bắc Giang", StaticKM: 65},
	{From: "Thái Nguyên", To: "Lạng Sơn", StaticKM: 130},
	{From: "Lạng Sơn", To: "Bắc Giang", StaticKM: 105},
	{From: "Lạng Sơn", To: "Hải Dương", StaticKM: 150},
	{From: "Lạng Sơn", To: "Quảng Ninh", StaticKM: 150},
	{From: "Bắc Giang", To: "Bắc Ninh", StaticKM: 20},
	{From: "Bắc Giang", To: "Hải Dương", StaticKM: 55},
	{From: "Bắc Giang", To: "Hải Phòng", StaticKM: 98},
	{From: "Bắc Giang", To: "Quảng Ninh", StaticKM: 120},

	// --- Red River Delta ---
	{From: "Hà Nội", To: "Bắc Ninh", StaticKM: 35},
	{From: "Hà Nội", To: "Hòa Bình", StaticKM: 75},
	{From: "Hà Nội", To: "Hưng Yên", StaticKM: 55},
	{From: "Hà Nội", To: "Hải Dương", StaticKM: 60},
	{From: "Hà Nội", To: "Hà Nam", StaticKM: 60},
	{From: "Hà Nội", To: "Hải Phòng", StaticKM: 105}, // CT.04 Expressway
	{From: "Bắc Ninh", To: "Hưng Yên", StaticKM: 65},
	{From: "Bắc Ninh", To: "Hải Dương", StaticKM: 50},
	{From: "Hải Dương", To: "Hải Phòng", StaticKM: 45},
	{From: "Hải Dương", To: "Hưng Yên", StaticKM: 45},
	{From: "Hải Dương", To: "Thái Bình", StaticKM: 65},
	{From: "Hải Dương", To: "Quảng Ninh", StaticKM: 95},
	{From: "Hải Phòng", To: "Quảng Ninh", StaticKM: 55},
	{From: "Hải Phòng", To: "Thái Bình", StaticKM: 70},
	{From: "Hải Phòng", To: "Hà Nam", StaticKM: 108},
	{From: "Hưng Yên", To: "Hà Nam", StaticKM: 20},
	{From: "Hưng Yên", To: "Hòa Bình", StaticKM: 114},
	{From: "Hưng Yên", To: "Thái Bình", StaticKM: 45},
	{From: "Hưng Yên", To: "Nam Định", StaticKM: 35},
	{From: "Thái Bình", To: "Nam Định", StaticKM: 22},
	{From: "Hà Nam", To: "Nam Định", StaticKM: 30},
	{From: "Hà Nam", To: "Ninh Bình", StaticKM: 35},
	{From: "Hà Nam", To: "Hòa Bình", StaticKM: 70},
	{From: "Nam Định", To: "Ninh Bình", StaticKM: 30},
	{From: "Ninh Bình", To: "Hòa Bình", StaticKM: 90},

	// --- North Central Coast (Bắc Trung Bộ) ---
	{From: "Ninh Bình", To: "Thanh Hóa", StaticKM: 60},
	{From: "Hòa Bình", To: "Thanh Hóa", StaticKM: 135},
	{From: "Thanh Hóa", To: "Nghệ An", StaticKM: 140},
	{From: "Nghệ An", To: "Hà Tĩnh", StaticKM: 50},
	{From: "Hà Tĩnh", To: "Quảng Bình", StaticKM: 145},
	{From: "Quảng Bình", To: "Quảng Trị", StaticKM: 95},
	{From: "Quảng Trị", To: "Huế", StaticKM: 70},

	// --- South Central Coast & Central Highlands ---
	{From: "Huế", To: "Đà Nẵng", StaticKM: 95},
	{From: "Đà Nẵng", To: "Quảng Nam", StaticKM: 70},
	{From: "Quảng Nam", To: "Quảng Ngãi", StaticKM: 65},
	{From: "Quảng Nam", To: "Kon Tum", StaticKM: 205},
	{From: "Quảng Ngãi", To: "Bình Định", StaticKM: 175},
	{From: "Quảng Ngãi", To: "Kon Tum", StaticKM: 185},
	{From: "Kon Tum", To: "Gia Lai", StaticKM: 50},
	{From: "Bình Định", To: "Gia Lai", StaticKM: 165},
	{From: "Bình Định", To: "Phú Yên", StaticKM: 100},
	{From: "Gia Lai", To: "Đắk Lắk", StaticKM: 180},
	{From: "Gia Lai", To: "Phú Yên", StaticKM: 215},
	{From: "Phú Yên", To: "Khánh Hòa", StaticKM: 120},
	{From: "Phú Yên", To: "Đắk Lắk", StaticKM: 195},
	{From: "Khánh Hòa", To: "Đắk Lắk", StaticKM: 185},
	{From: "Khánh Hòa", To: "Lâm Đồng", StaticKM: 135},
	{From: "Khánh Hòa", To: "Ninh Thuận", StaticKM: 100},
	{From: "Đắk Lắk", To: "Đắk Nông", StaticKM: 125},
	{From: "Đắk Lắk", To: "Lâm Đồng", StaticKM: 205},
	{From: "Ninh Thuận", To: "Lâm Đồng", StaticKM: 110},
	{From: "Ninh Thuận", To: "Bình Thuận", StaticKM: 150},
	{From: "Lâm Đồng", To: "Đắk Nông", StaticKM: 160},
	{From: "Lâm Đồng", To: "Bình Thuận", StaticKM: 160},
	{From: "Bình Thuận", To: "Đắk Nông", StaticKM: 208},
	{From: "Lâm Đồng", To: "Đồng Nai", StaticKM: 270},
	{From: "Đắk Nông", To: "Bình Phước", StaticKM: 125},

	// --- Southeast (Đông Nam Bộ) ---
	{From: "Bình Thuận", To: "Đồng Nai", StaticKM: 160},
	{From: "Bình Thuận", To: "Bà Rịa - Vũng Tàu", StaticKM: 145},
	{From: "Bình Phước", To: "Bình Dương", StaticKM: 85},
	{From: "Bình Phước", To: "Đồng Nai", StaticKM: 110},
	{From: "Bình Phước", To: "Tây Ninh", StaticKM: 115},
	{From: "Tây Ninh", To: "Bình Dương", StaticKM: 85},
	{From: "Tây Ninh", To: "Hồ Chí Minh", StaticKM: 95},
	{From: "Tây Ninh", To: "Long An", StaticKM: 115},
	{From: "Bình Dương", To: "Đồng Nai", StaticKM: 25},
	{From: "Bình Dương", To: "Hồ Chí Minh", StaticKM: 25},
	{From: "Bình Dương", To: "Long An", StaticKM: 69},
	{From: "Đồng Nai", To: "Hồ Chí Minh", StaticKM: 30},
	{From: "Đồng Nai", To: "Bà Rịa - Vũng Tàu", StaticKM: 85},
	{From: "Hồ Chí Minh", To: "Bà Rịa - Vũng Tàu", StaticKM: 95},

	// --- Mekong Delta (Đồng bằng sông Cửu Long) ---
	{From: "Hồ Chí Minh", To: "Long An", StaticKM: 45},
	{From: "Long An", To: "Tiền Giang", StaticKM: 25},
	{From: "Long An", To: "Đồng Tháp", StaticKM: 105},
	{From: "Tiền Giang", To: "Bến Tre", StaticKM: 16},
	{From: "Tiền Giang", To: "Vĩnh Long", StaticKM: 65},
	{From: "Tiền Giang", To: "Đồng Tháp", StaticKM: 95},
	{From: "Bến Tre", To: "Trà Vinh", StaticKM: 55},
	{From: "Bến Tre", To: "Vĩnh Long", StaticKM: 60},
	{From: "Trà Vinh", To: "Vĩnh Long", StaticKM: 65},
	{From: "Trà Vinh", To: "Cần Thơ", StaticKM: 83},
	{From: "Trà Vinh", To: "Sóc Trăng", StaticKM: 70},
	{From: "Vĩnh Long", To: "Đồng Tháp", StaticKM: 45},
	{From: "Vĩnh Long", To: "An Giang", StaticKM: 75},
	{From: "Vĩnh Long", To: "Cần Thơ", StaticKM: 35},
	{From: "Vĩnh Long", To: "Hậu Giang", StaticKM: 80},
	{From: "Đồng Tháp", To: "An Giang", StaticKM: 35},
	{From: "Đồng Tháp", To: "Kiên Giang", StaticKM: 96},
	{From: "Đồng Tháp", To: "Cần Thơ", StaticKM: 65},
	{From: "An Giang", To: "Cần Thơ", StaticKM: 60},
	{From: "An Giang", To: "Kiên Giang", StaticKM: 75},
	{From: "An Giang", To: "Hậu Giang", StaticKM: 85},
	{From: "Kiên Giang", To: "Cần Thơ", StaticKM: 115},
	{From: "Kiên Giang", To: "Hậu Giang", StaticKM: 55},
	{From: "Kiên Giang", To: "Cà Mau", StaticKM: 130},
	{From: "Cần Thơ", To: "Hậu Giang", StaticKM: 55},
	{From: "Cần Thơ", To: "Sóc Trăng", StaticKM: 60},
	{From: "Hậu Giang", To: "Sóc Trăng", StaticKM: 65},
	{From: "Hậu Giang", To: "Bạc Liêu", StaticKM: 75},
	{From: "Hậu Giang", To: "Cà Mau", StaticKM: 110},
	{From: "Sóc Trăng", To: "Bạc Liêu", StaticKM: 50},
	{From: "Bạc Liêu", To: "Cà Mau", StaticKM: 65},
}

type osrmTableResp struct {
	Code      string      `json:"code"`
	Distances [][]float64 `json:"distances"`
}

func fetchOSRMMatrix(baseURL string, provs []ProvinceSeed) ([][]int, error) {
	coords := make([]string, len(provs))
	for i, p := range provs {
		coords[i] = fmt.Sprintf("%.5f,%.5f", p.Lon, p.Lat)
	}
	u := fmt.Sprintf("%s/table/v1/driving/%s?annotations=distance",
		strings.TrimRight(baseURL, "/"),
		strings.Join(coords, ";"),
	)

	client := &http.Client{Timeout: 30 * time.Second}
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "mini-delivery-gendata/1.0")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("OSRM HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var parsed osrmTableResp
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, err
	}
	if parsed.Code != "Ok" || len(parsed.Distances) != len(provs) {
		return nil, fmt.Errorf("unexpected OSRM response: code=%q rows=%d", parsed.Code, len(parsed.Distances))
	}

	n := len(provs)
	mat := make([][]int, n)
	for i := 0; i < n; i++ {
		mat[i] = make([]int, n)
		if len(parsed.Distances[i]) != n {
			return nil, fmt.Errorf("row %d length %d != %d", i, len(parsed.Distances[i]), n)
		}
		for j := 0; j < n; j++ {
			if i == j {
				mat[i][j] = 0
				continue
			}
			// Symmetrize directional driving distances via average (rounded to nearest km)
			avgM := (parsed.Distances[i][j] + parsed.Distances[j][i]) / 2.0
			km := int(math.Round(avgM / 1000.0))
			if km < 1 {
				km = 1
			}
			mat[i][j] = km
		}
	}
	return mat, nil
}

func floydWarshall(n int, edges [][3]int) [][]int {
	const inf = 1 << 29
	d := make([][]int, n)
	for i := 0; i < n; i++ {
		d[i] = make([]int, n)
		for j := 0; j < n; j++ {
			if i == j {
				d[i][j] = 0
			} else {
				d[i][j] = inf
			}
		}
	}
	for _, e := range edges {
		u, v, w := e[0], e[1], e[2]
		if w < d[u][v] {
			d[u][v] = w
			d[v][u] = w
		}
	}
	for k := 0; k < n; k++ {
		for i := 0; i < n; i++ {
			if d[i][k] == inf {
				continue
			}
			for j := 0; j < n; j++ {
				if d[i][k]+d[k][j] < d[i][j] {
					d[i][j] = d[i][k] + d[k][j]
				}
			}
		}
	}
	return d
}

func haversineKM(lat1, lon1, lat2, lon2 float64) float64 {
	const earthR = 6371.0
	rad := func(deg float64) float64 { return deg * math.Pi / 180.0 }
	dLat := rad(lat2 - lat1)
	dLon := rad(lon2 - lon1)
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(rad(lat1))*math.Cos(rad(lat2))*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * earthR * math.Asin(math.Sqrt(a))
}

func copyFileVerbatim(src, dst string) error {
	raw, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, raw, 0644)
}

func main() {
	outDir := flag.String("out", "./data-vn", "Output data directory")
	baseDir := flag.String("base", "./data", "Base data directory to copy unchanged files (fees.json, fuel-prices.json)")
	source := flag.String("source", "osrm", "Road distance source: osrm | static")
	osrmURL := flag.String("osrm-url", "https://router.project-osrm.org", "OSRM server base URL")
	maxStretch := flag.Float64("max-stretch", 1.10, "Max allowed ratio (graph_km / osrm_km) before adding short domestic shortcut edge (osrm mode)")
	maxExtraEdges := flag.Int("max-extra-edges", 0, "Optional max extra domestic shortcut edges (<= max-shortcut-km) added by greedy check")
	maxShortcutKM := flag.Int("max-shortcut-km", 220, "Upper bound in km for any greedy shortcut edge (prevents cross-border Laos/Cambodia shortcuts)")
	flag.Parse()

	if len(provinces) != 63 {
		fmt.Fprintf(os.Stderr, "expected 63 provinces, got %d\n", len(provinces))
		os.Exit(1)
	}

	if err := os.MkdirAll(*outDir, 0755); err != nil {
		fmt.Fprintf(os.Stderr, "mkdir %s: %v\n", *outDir, err)
		os.Exit(1)
	}

	idxByName := make(map[string]int, len(provinces))
	for i, p := range provinces {
		idxByName[p.Name] = i
	}

	// 1. Copy unchanged files verbatim (fees.json, fuel-prices.json)
	for _, unchanged := range []string{"fees.json", "fuel-prices.json"} {
		if err := copyFileVerbatim(filepath.Join(*baseDir, unchanged), filepath.Join(*outDir, unchanged)); err != nil {
			fmt.Fprintf(os.Stderr, "copy %s: %v\n", unchanged, err)
			os.Exit(1)
		}
	}

	// 2. Write provinces.json
	provNames := make([]string, len(provinces))
	for i, p := range provinces {
		provNames[i] = p.Name
	}
	if err := writeJSONIndent(filepath.Join(*outDir, "provinces.json"), provNames); err != nil {
		fmt.Fprintf(os.Stderr, "write provinces.json: %v\n", err)
		os.Exit(1)
	}

	// 3. Write regions.json (ordered deterministically by province)
	regionMap := make(map[string]string, len(provinces))
	for _, p := range provinces {
		regionMap[p.Name] = p.Region
	}
	if err := writeJSONIndent(filepath.Join(*outDir, "regions.json"), regionMap); err != nil {
		fmt.Fprintf(os.Stderr, "write regions.json: %v\n", err)
		os.Exit(1)
	}

	// 4. Write capacity.json (pre-merger 63 + 7 regions; post-merger 34 aggregated + 7 regions)
	preHubs := make(map[string]int, len(provinces)+len(regionalHubCapsKG))
	postHubs := make(map[string]int, 34+len(regionalHubCapsKG))
	for _, p := range provinces {
		preHubs[p.Name] = p.PreCapKG
		postHubs[p.NewProv] += p.PreCapKG
	}
	for reg, capKG := range regionalHubCapsKG {
		preHubs[reg] = capKG
		postHubs[reg] = capKG
	}
	type capBoard struct {
		EffectiveFrom string         `json:"effective_from"`
		Hubs          map[string]int `json:"hubs"`
	}
	capBoards := []capBoard{
		{EffectiveFrom: "2025-06-01", Hubs: preHubs},
		{EffectiveFrom: "2025-07-01", Hubs: postHubs},
	}
	if err := writeJSONIndent(filepath.Join(*outDir, "capacity.json"), capBoards); err != nil {
		fmt.Fprintf(os.Stderr, "write capacity.json: %v\n", err)
		os.Exit(1)
	}

	// 5. Write mapping.csv (63 capital rows + 8 familiar worked-example rows)
	fMap, err := os.Create(filepath.Join(*outDir, "mapping.csv"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "create mapping.csv: %v\n", err)
		os.Exit(1)
	}
	w := csv.NewWriter(fMap)
	_ = w.Write([]string{"old_province", "old_district", "old_ward", "new_province", "new_ward", "effective_from"})
	for _, p := range provinces {
		_ = w.Write([]string{p.Name, p.OldDist, p.OldWard, p.NewProv, p.NewWard, "2025-07-01"})
	}
	for _, extra := range extraMappingRows {
		_ = w.Write([]string{extra.OldProv, extra.OldDist, extra.OldWard, extra.NewProv, extra.NewWard, "2025-07-01"})
	}
	w.Flush()
	if err := fMap.Close(); err != nil {
		fmt.Fprintf(os.Stderr, "close mapping.csv: %v\n", err)
		os.Exit(1)
	}

	// 6. Build roads.json (OSRM driving distances + greedy stretch check, or researched static fallback)
	var osrmMat [][]int
	usedOSRM := false
	if *source == "osrm" {
		fmt.Printf("Querying OSRM driving distance matrix for %d Vietnam provinces (%s)...\n", len(provinces), *osrmURL)
		mat, err := fetchOSRMMatrix(*osrmURL, provinces)
		if err != nil {
			fmt.Fprintf(os.Stderr, "WARNING: OSRM lookup failed (%v); falling back to researched static highway distances.\n", err)
		} else {
			osrmMat = mat
			usedOSRM = true
			fmt.Println("OSRM 63x63 driving distance matrix fetched successfully.")
		}
	}

	seenEdge := make(map[string]bool, len(baseRoadTopology))
	edgeList := make([][3]int, 0, len(baseRoadTopology)+*maxExtraEdges)
	for _, e := range baseRoadTopology {
		u, okU := idxByName[e.From]
		v, okV := idxByName[e.To]
		if !okU || !okV {
			fmt.Fprintf(os.Stderr, "invalid edge endpoint: %q -> %q\n", e.From, e.To)
			os.Exit(1)
		}
		if u > v {
			u, v = v, u
		}
		key := fmt.Sprintf("%d|%d", u, v)
		if seenEdge[key] {
			continue
		}
		seenEdge[key] = true
		km := e.StaticKM
		if usedOSRM {
			km = osrmMat[u][v]
		}
		edgeList = append(edgeList, [3]int{u, v, km})
	}

	// Greedy stretch refinement when OSRM matrix is available:
	// Add highway shortcut edges if any pair's graph shortest path exceeds maxStretch * osrmKM.
	addedShortcuts := 0
	if usedOSRM && *maxStretch > 1.0 {
		for addedShortcuts < *maxExtraEdges {
			apsp := floydWarshall(len(provinces), edgeList)
			worstRatio := 1.0
			bestU, bestV := -1, -1
			for i := 0; i < len(provinces); i++ {
				for j := i + 1; j < len(provinces); j++ {
					if osrmMat[i][j] <= 0 || osrmMat[i][j] > *maxShortcutKM {
						continue
					}
					ratio := float64(apsp[i][j]) / float64(osrmMat[i][j])
					if ratio > worstRatio {
						worstRatio = ratio
						bestU, bestV = i, j
					}
				}
			}
			if worstRatio <= *maxStretch || bestU == -1 {
				break
			}
			key := fmt.Sprintf("%d|%d", bestU, bestV)
			if seenEdge[key] {
				break
			}
			seenEdge[key] = true
			edgeList = append(edgeList, [3]int{bestU, bestV, osrmMat[bestU][bestV]})
			addedShortcuts++
			fmt.Printf("  + Added expressway shortcut #%d: %s <-> %s (%d km, reduced worst stretch %.3fx)\n",
				addedShortcuts, provinces[bestU].Name, provinces[bestV].Name, osrmMat[bestU][bestV], worstRatio)
		}
	}

	// Sort edges deterministically by (fromIdx, toIdx)
	sort.Slice(edgeList, func(i, j int) bool {
		if edgeList[i][0] != edgeList[j][0] {
			return edgeList[i][0] < edgeList[j][0]
		}
		return edgeList[i][1] < edgeList[j][1]
	})

	type roadJSON struct {
		From string `json:"from"`
		To   string `json:"to"`
		KM   int    `json:"km"`
	}
	type roadsFile struct {
		EffectiveFrom  string     `json:"effective_from"`
		MotorbikeMaxKM int        `json:"motorbike_max_km"`
		ExtraDayKM     int        `json:"extra_day_km"`
		Roads          []roadJSON `json:"roads"`
	}
	outRoads := roadsFile{
		EffectiveFrom:  "2025-09-01",
		MotorbikeMaxKM: 50,
		ExtraDayKM:     500,
		Roads:          make([]roadJSON, 0, len(edgeList)),
	}
	for _, e := range edgeList {
		outRoads.Roads = append(outRoads.Roads, roadJSON{
			From: provinces[e[0]].Name,
			To:   provinces[e[1]].Name,
			KM:   e[2],
		})
	}
	if err := writeJSONIndent(filepath.Join(*outDir, "roads.json"), outRoads); err != nil {
		fmt.Fprintf(os.Stderr, "write roads.json: %v\n", err)
		os.Exit(1)
	}

	// Print verification summary
	finalAPSP := floydWarshall(len(provinces), edgeList)
	maxStretchSeen := 1.0
	sumStretch := 0.0
	pairCount := 0
	minHavRatio, maxHavRatio := 999.0, 0.0
	for i := 0; i < len(provinces); i++ {
		for j := i + 1; j < len(provinces); j++ {
			d := finalAPSP[i][j]
			if d >= 1<<28 {
				fmt.Fprintf(os.Stderr, "ERROR: disconnected pair %s <-> %s\n", provinces[i].Name, provinces[j].Name)
				os.Exit(1)
			}
			hav := haversineKM(provinces[i].Lat, provinces[i].Lon, provinces[j].Lat, provinces[j].Lon)
			if hav > 0 {
				r := float64(d) / hav
				if r < minHavRatio {
					minHavRatio = r
				}
				if r > maxHavRatio {
					maxHavRatio = r
				}
			}
			if usedOSRM && osrmMat[i][j] > 0 {
				s := float64(d) / float64(osrmMat[i][j])
				if s > maxStretchSeen {
					maxStretchSeen = s
				}
				sumStretch += s
				pairCount++
			}
		}
	}

	fmt.Printf("\nGenerated %s successfully:\n", *outDir)
	fmt.Printf("  Provinces:  %d (63 pre-merger -> 34 post-merger, 7 regions)\n", len(provinces))
	fmt.Printf("  Road edges: %d (base %d + %d shortcuts; source=%s)\n", len(edgeList), len(baseRoadTopology), addedShortcuts, map[bool]string{true: "osrm", false: "static"}[usedOSRM])
	fmt.Printf("  Haversine ratio across all 1,953 pairs: min=%.2fx max=%.2fx\n", minHavRatio, maxHavRatio)
	if usedOSRM && pairCount > 0 {
		fmt.Printf("  OSRM stretch across all 1,953 pairs:    avg=%.4fx max=%.4fx\n", sumStretch/float64(pairCount), maxStretchSeen)
	}
	hn, hcm, dn, lc, cm := idxByName["Hà Nội"], idxByName["Hồ Chí Minh"], idxByName["Đà Nẵng"], idxByName["Lào Cai"], idxByName["Cà Mau"]
	fmt.Printf("  Sample corridors: Hà Nội<->HCM=%dkm, Hà Nội<->Đà Nẵng=%dkm, Đà Nẵng<->HCM=%dkm, Lào Cai<->Cà Mau=%dkm\n",
		finalAPSP[hn][hcm], finalAPSP[hn][dn], finalAPSP[dn][hcm], finalAPSP[lc][cm])
}

func writeJSONIndent(path string, v interface{}) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	return os.WriteFile(path, b, 0644)
}
