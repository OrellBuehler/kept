package capitaltax

// Canton is a canton with the town whose communal tax is used.
type Canton struct {
	Code string `json:"code"`
	Name string `json:"name"`
	Town string `json:"town"`
}

// Cantons are all of them by name.
var Cantons = []Canton{
	{"AG", "Aargau", "Aarau"},
	{"AR", "Appenzell Ausserrhoden", "Herisau"},
	{"AI", "Appenzell Innerrhoden", "Appenzell"},
	{"BL", "Basel-Landschaft", "Liestal"},
	{"BS", "Basel-Stadt", "Basel"},
	{"BE", "Bern", "Bern"},
	{"FR", "Fribourg", "Fribourg"},
	{"GE", "Geneva", "Geneva"},
	{"GL", "Glarus", "Glarus"},
	{"GR", "Graubünden", "Chur"},
	{"JU", "Jura", "Delémont"},
	{"LU", "Lucerne", "Lucerne"},
	{"NE", "Neuchâtel", "Neuchâtel"},
	{"NW", "Nidwalden", "Stans"},
	{"OW", "Obwalden", "Sarnen"},
	{"SG", "St. Gallen", "St. Gallen"},
	{"SH", "Schaffhausen", "Schaffhausen"},
	{"SZ", "Schwyz", "Schwyz"},
	{"SO", "Solothurn", "Solothurn"},
	{"TG", "Thurgau", "Frauenfeld"},
	{"TI", "Ticino", "Bellinzona"},
	{"UR", "Uri", "Altdorf"},
	{"VS", "Valais", "Sion"},
	{"VD", "Vaud", "Lausanne"},
	{"ZG", "Zug", "Zug"},
	{"ZH", "Zurich", "Zurich"},
}

func CantonOf(code string) (Canton, bool) {
	for _, c := range Cantons {
		if c.Code == code {
			return c, true
		}
	}
	return Canton{}, false
}
