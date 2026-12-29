package geo

import (
	"math"
	"regexp"
	"strings"
)

type cityEntry struct {
	Name        string
	Country     string
	CountryCode string
	Lat         float64
	Lon         float64
}

// europeanCities provides fast zero-network nearest-town & country resolution across
// Central/Eastern Europe and neighboring countries reachable on EU_868 LoRa meshes.
var europeanCities = []cityEntry{
	// Hungary (HU)
	{"Budapest", "Hungary", "HU", 47.4979, 19.0402},
	{"Debrecen", "Hungary", "HU", 47.5316, 21.6273},
	{"Szeged", "Hungary", "HU", 46.2530, 20.1414},
	{"Miskolc", "Hungary", "HU", 48.1035, 20.7784},
	{"Pecs", "Hungary", "HU", 46.0727, 18.2323},
	{"Gyor", "Hungary", "HU", 47.6875, 17.6504},
	{"Nyiregyhaza", "Hungary", "HU", 47.9554, 21.7167},
	{"Kecskemet", "Hungary", "HU", 46.9062, 19.6913},
	{"Szekesfehervar", "Hungary", "HU", 47.1860, 18.4221},
	{"Szombathely", "Hungary", "HU", 47.2307, 16.6218},
	{"Szolnok", "Hungary", "HU", 47.1730, 20.1994},
	{"Tatabanya", "Hungary", "HU", 47.5692, 18.4048},
	{"Kaposvar", "Hungary", "HU", 46.3594, 17.7968},
	{"Erd", "Hungary", "HU", 47.3783, 18.9219},
	{"Veszprem", "Hungary", "HU", 47.0933, 17.9115},
	{"Bekescsaba", "Hungary", "HU", 46.6736, 21.0877},
	{"Zalaegerszeg", "Hungary", "HU", 46.8417, 16.8416},
	{"Sopron", "Hungary", "HU", 47.6817, 16.5845},
	{"Eger", "Hungary", "HU", 47.9025, 20.3772},
	{"Nagykanizsa", "Hungary", "HU", 46.4535, 16.9910},
	{"Dunaujvaros", "Hungary", "HU", 46.9619, 18.9355},
	{"Hodmezovasarhely", "Hungary", "HU", 46.4181, 20.3300},
	{"Salgotarjan", "Hungary", "HU", 48.0935, 19.7999},
	{"Vac", "Hungary", "HU", 47.7755, 19.1361},
	{"Esztergom", "Hungary", "HU", 47.7853, 18.7403},
	{"Szentendre", "Hungary", "HU", 47.6694, 19.0756},
	{"Godollo", "Hungary", "HU", 47.5966, 19.3552},
	{"Cegled", "Hungary", "HU", 47.1727, 19.7995},
	{"Baja", "Hungary", "HU", 46.1811, 18.9551},
	{"Szekszard", "Hungary", "HU", 46.3474, 18.7062},
	{"Mosonmagyarovar", "Hungary", "HU", 47.8679, 17.2699},
	{"Siofok", "Hungary", "HU", 46.9041, 18.0580},
	{"Keszthely", "Hungary", "HU", 46.7655, 17.2480},
	{"Gyongyos", "Hungary", "HU", 47.7826, 19.9280},
	{"Papa", "Hungary", "HU", 47.3300, 17.4674},
	{"Balassagyarmat", "Hungary", "HU", 48.0730, 19.2961},
	{"Hatvan", "Hungary", "HU", 47.6694, 19.6828},
	{"Ajka", "Hungary", "HU", 47.1006, 17.5589},
	{"Tata", "Hungary", "HU", 47.6529, 18.3184},
	{"Komarom", "Hungary", "HU", 47.7432, 18.1191},
	{"Szigetszentmiklos", "Hungary", "HU", 47.3456, 19.0480},
	{"Dunakeszi", "Hungary", "HU", 47.6305, 19.1386},

	// Slovakia (SK)
	{"Bratislava", "Slovakia", "SK", 48.1486, 17.1077},
	{"Kosice", "Slovakia", "SK", 48.7164, 21.2611},
	{"Presov", "Slovakia", "SK", 48.9984, 21.2339},
	{"Zilina", "Slovakia", "SK", 49.2231, 18.7394},
	{"Nitra", "Slovakia", "SK", 48.3061, 18.0764},
	{"Banska Bystrica", "Slovakia", "SK", 48.7363, 19.1462},
	{"Trnava", "Slovakia", "SK", 48.3774, 17.5872},
	{"Trencin", "Slovakia", "SK", 48.8945, 18.0444},
	{"Martin", "Slovakia", "SK", 49.0636, 18.9214},
	{"Poprad", "Slovakia", "SK", 49.0614, 20.2979},
	{"Prievidza", "Slovakia", "SK", 48.7745, 18.6275},
	{"Zvolen", "Slovakia", "SK", 48.5744, 19.1532},
	{"Povazska Bystrica", "Slovakia", "SK", 49.1215, 18.4217},
	{"Nove Zamky", "Slovakia", "SK", 47.9854, 18.1619},
	{"Komarno", "Slovakia", "SK", 47.7636, 18.1226},
	{"Lucenec", "Slovakia", "SK", 48.3325, 19.6671},
	{"Puchov", "Slovakia", "SK", 49.1249, 18.3260},
	{"Kremnica", "Slovakia", "SK", 48.7052, 18.9183},
	{"Levice", "Slovakia", "SK", 48.2156, 18.6071},
	{"Dunajska Streda", "Slovakia", "SK", 47.9927, 17.6121},
	{"Galanta", "Slovakia", "SK", 48.1900, 17.7275},
	{"Piestany", "Slovakia", "SK", 48.5918, 17.8259},
	{"Ruzomberok", "Slovakia", "SK", 49.0748, 19.3075},
	{"Senica", "Slovakia", "SK", 48.6792, 17.3669},
	{"Malacky", "Slovakia", "SK", 48.4360, 17.0219},

	// Austria (AT)
	{"Vienna", "Austria", "AT", 48.2082, 16.3738},
	{"Graz", "Austria", "AT", 47.0707, 15.4395},
	{"Linz", "Austria", "AT", 48.3069, 14.2858},
	{"Salzburg", "Austria", "AT", 47.8095, 13.0550},
	{"Innsbruck", "Austria", "AT", 47.2692, 11.4041},
	{"Klagenfurt", "Austria", "AT", 46.6365, 14.3122},
	{"Eisenstadt", "Austria", "AT", 47.8456, 16.5189},
	{"Wiener Neustadt", "Austria", "AT", 47.8151, 16.2465},
	{"Sankt Polten", "Austria", "AT", 48.2047, 15.6256},
	{"Bregenz", "Austria", "AT", 47.5031, 9.7471},
	{"Villach", "Austria", "AT", 46.6103, 13.8558},
	{"Wels", "Austria", "AT", 48.1575, 14.0289},

	// Czechia (CZ)
	{"Prague", "Czechia", "CZ", 50.0755, 14.4378},
	{"Brno", "Czechia", "CZ", 49.1951, 16.6068},
	{"Ostrava", "Czechia", "CZ", 49.8209, 18.2625},
	{"Plzen", "Czechia", "CZ", 49.7384, 13.3736},
	{"Olomouc", "Czechia", "CZ", 49.5938, 17.2509},
	{"Zlin", "Czechia", "CZ", 49.2265, 17.6677},
	{"Hodonin", "Czechia", "CZ", 48.8489, 17.1324},
	{"Ceske Budejovice", "Czechia", "CZ", 48.9745, 14.4743},
	{"Liberec", "Czechia", "CZ", 50.7663, 15.0543},

	// Poland (PL)
	{"Warsaw", "Poland", "PL", 52.2297, 21.0122},
	{"Krakow", "Poland", "PL", 50.0647, 19.9450},
	{"Wroclaw", "Poland", "PL", 51.1079, 17.0385},
	{"Katowice", "Poland", "PL", 50.2649, 19.0238},
	{"Gdansk", "Poland", "PL", 54.3520, 18.6466},
	{"Poznan", "Poland", "PL", 52.4064, 16.9252},
	{"Rzeszow", "Poland", "PL", 50.0412, 21.9991},
	{"Zakopane", "Poland", "PL", 49.2992, 19.9496},
	{"Bielsko-Biala", "Poland", "PL", 49.8224, 19.0444},

	// Romania (RO)
	{"Bucharest", "Romania", "RO", 44.4268, 26.1025},
	{"Timisoara", "Romania", "RO", 45.7489, 21.2087},
	{"Oradea", "Romania", "RO", 47.0465, 21.9189},
	{"Arad", "Romania", "RO", 46.1866, 21.3123},
	{"Satu Mare", "Romania", "RO", 47.8017, 22.8576},
	{"Cluj-Napoca", "Romania", "RO", 46.7712, 23.6236},
	{"Brasov", "Romania", "RO", 45.6427, 25.5887},

	// Serbia (RS)
	{"Belgrade", "Serbia", "RS", 44.7866, 20.4489},
	{"Novi Sad", "Serbia", "RS", 45.2671, 19.8335},
	{"Subotica", "Serbia", "RS", 46.1005, 19.6651},
	{"Nis", "Serbia", "RS", 43.3209, 21.8958},

	// Croatia (HR)
	{"Zagreb", "Croatia", "HR", 45.8150, 15.9819},
	{"Osijek", "Croatia", "HR", 45.5550, 18.6955},
	{"Varazdin", "Croatia", "HR", 46.3044, 16.3378},
	{"Rijeka", "Croatia", "HR", 45.3271, 14.4422},
	{"Split", "Croatia", "HR", 43.5081, 16.4402},

	// Slovenia (SI)
	{"Ljubljana", "Slovenia", "SI", 46.0569, 14.5058},
	{"Maribor", "Slovenia", "SI", 46.5547, 15.6459},
	{"Murska Sobota", "Slovenia", "SI", 46.6625, 16.1664},
	{"Koper", "Slovenia", "SI", 45.5481, 13.7302},

	// Ukraine (UA)
	{"Uzhhorod", "Ukraine", "UA", 48.6208, 22.2879},
	{"Mukachevo", "Ukraine", "UA", 48.4414, 22.7178},
	{"Lviv", "Ukraine", "UA", 49.8397, 24.0297},
	{"Kyiv", "Ukraine", "UA", 50.4501, 30.5234},

	// Germany (DE), Switzerland (CH), Italy (IT)
	{"Munich", "Germany", "DE", 48.1351, 11.5820},
	{"Berlin", "Germany", "DE", 52.5200, 13.4050},
	{"Passau", "Germany", "DE", 48.5667, 13.4319},
	{"Regensburg", "Germany", "DE", 49.0134, 12.1016},
	{"Nuremberg", "Germany", "DE", 49.4521, 11.0767},
	{"Zurich", "Switzerland", "CH", 47.3769, 8.5417},
	{"Bern", "Switzerland", "CH", 46.9480, 7.4474},
	{"Udine", "Italy", "IT", 46.0711, 13.2346},
	{"Trieste", "Italy", "IT", 45.6495, 13.7768},
	{"Milan", "Italy", "IT", 45.4642, 9.1900},
}

func haversineKm(lat1, lon1, lat2, lon2 float64) float64 {
	const earthKm = 6371.0
	toRad := func(deg float64) float64 { return deg * math.Pi / 180.0 }
	dLat := toRad(lat2 - lat1)
	dLon := toRad(lon2 - lon1)
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(toRad(lat1))*math.Cos(toRad(lat2))*math.Sin(dLon/2)*math.Sin(dLon/2)
	c := 2 * math.Asin(math.Min(1.0, math.Sqrt(a)))
	return earthKm * c
}

// NearestTown returns the closest known town, country, country code, and distance in km.
func NearestTown(lat, lon float64) (town, country, countryCode string, distKm float64) {
	bestDist := math.Inf(1)
	var best cityEntry
	for _, c := range europeanCities {
		d := haversineKm(lat, lon, c.Lat, c.Lon)
		if d < bestDist {
			bestDist = d
			best = c
		}
	}
	return best.Name, best.Country, best.CountryCode, math.Round(bestDist*10) / 10
}

var countryNamesByCode = map[string]string{
	"HU": "Hungary",
	"SK": "Slovakia",
	"AT": "Austria",
	"CZ": "Czechia",
	"PL": "Poland",
	"RO": "Romania",
	"RS": "Serbia",
	"HR": "Croatia",
	"SI": "Slovenia",
	"UA": "Ukraine",
	"DE": "Germany",
	"CH": "Switzerland",
	"IT": "Italy",
}

var callsignRegex = regexp.MustCompile(`\b(HA|HG|OM|OE|OK|OL|SP|SQ|YO|9A|YU|S5)[0-9][A-Z0-9]{1,4}\b`)

// CountryFromNameHint infers country from common MeshCore node naming prefixes/suffixes or ham callsigns.
func CountryFromNameHint(name string) (country, countryCode string) {
	upper := strings.ToUpper(strings.TrimSpace(name))
	if upper == "" {
		return "", ""
	}
	for cc, cname := range countryNamesByCode {
		if strings.HasPrefix(upper, cc+"-") || strings.HasPrefix(upper, cc+"_") || strings.HasPrefix(upper, cc+" ") ||
			strings.HasSuffix(upper, "-"+cc) || strings.HasSuffix(upper, "_"+cc) || strings.HasSuffix(upper, " "+cc) {
			return cname, cc
		}
	}
	if m := callsignRegex.FindStringSubmatch(upper); len(m) > 1 {
		switch m[1] {
		case "HA", "HG":
			return "Hungary", "HU"
		case "OM":
			return "Slovakia", "SK"
		case "OE":
			return "Austria", "AT"
		case "OK", "OL":
			return "Czechia", "CZ"
		case "SP", "SQ":
			return "Poland", "PL"
		case "YO":
			return "Romania", "RO"
		case "9A":
			return "Croatia", "HR"
		case "YU":
			return "Serbia", "RS"
		case "S5":
			return "Slovenia", "SI"
		}
	}
	return "", ""
}
