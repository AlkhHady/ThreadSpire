package visualization

import "strings"

var chainIDs = map[string]string{
	"recon":                     "01",
	"enumeration":               "02",
	"vulnerability-analysis":    "03",
	"web-app":                   "04",
	"exploitation":              "05",
	"password-attacks":          "06",
	"privesc":                   "07",
	"active-directory":          "08",
	"pivoting-lateral-movement": "09",
	"reporting-templates":       "10",
	"shells":                    "11",
	"cmd-powershell":            "12",
	"network-analysis":          "13",
	"cryptography":              "14",
	"social-engineering":        "15",
}

func ChainIDForModule(moduleID string) (string, bool) {
	category, name, ok := strings.Cut(moduleID, "/")
	if !ok || name == "" || strings.Contains(name, "/") {
		return "", false
	}
	id, ok := chainIDs[category]
	return id, ok
}
