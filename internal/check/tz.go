package check

// CountryTZ is the fallback when the IP lookup gives no exact timezone.
func CountryTZ(cc string) string {
	return countryTZ[cc]
}

var countryTZ = map[string]string{
	"US": "America/Los_Angeles", "CA": "America/Toronto", "MX": "America/Mexico_City",
	"BR": "America/Sao_Paulo", "AR": "America/Argentina/Buenos_Aires", "CL": "America/Santiago",
	"GB": "Europe/London", "IE": "Europe/Dublin", "FR": "Europe/Paris", "DE": "Europe/Berlin",
	"NL": "Europe/Amsterdam", "BE": "Europe/Brussels", "CH": "Europe/Zurich", "AT": "Europe/Vienna",
	"IT": "Europe/Rome", "ES": "Europe/Madrid", "PT": "Europe/Lisbon", "SE": "Europe/Stockholm",
	"NO": "Europe/Oslo", "DK": "Europe/Copenhagen", "FI": "Europe/Helsinki", "PL": "Europe/Warsaw",
	"CZ": "Europe/Prague", "UA": "Europe/Kyiv", "TR": "Europe/Istanbul", "IS": "Atlantic/Reykjavik",
	"JP": "Asia/Tokyo", "KR": "Asia/Seoul", "TW": "Asia/Taipei", "SG": "Asia/Singapore",
	"MY": "Asia/Kuala_Lumpur", "TH": "Asia/Bangkok", "VN": "Asia/Ho_Chi_Minh", "PH": "Asia/Manila",
	"ID": "Asia/Jakarta", "IN": "Asia/Kolkata", "AE": "Asia/Dubai", "SA": "Asia/Riyadh",
	"IL": "Asia/Jerusalem", "KZ": "Asia/Almaty", "AU": "Australia/Sydney", "NZ": "Pacific/Auckland",
	"ZA": "Africa/Johannesburg", "HK": "Asia/Hong_Kong", "MO": "Asia/Macau", "CN": "Asia/Shanghai",
}
