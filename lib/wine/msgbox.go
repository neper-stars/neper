package wine

import (
	"regexp"
	"strings"
)

// Example: 0108:trace:msgbox:MSGBOX_OnInit L"File s:\\game.x1 appears to be corrupt."
var messageBoxTrace = regexp.MustCompile(`trace:msgbox:\w+ L"(.*)"`)

var unescapeTrace = strings.NewReplacer(`\\`, `\`, `\n`, "\n", `\r`, "", `\t`, "\t", `\"`, `"`)

// LastMessageBox returns the text of the last message box a program opened,
// from what wine printed on stderr. It returns an empty string if there is none.
func LastMessageBox(stderr []string) string {
	for i := len(stderr) - 1; i >= 0; i-- {
		if m := messageBoxTrace.FindStringSubmatch(stderr[i]); m != nil {
			return unescapeTrace.Replace(m[1])
		}
	}
	return ""
}
