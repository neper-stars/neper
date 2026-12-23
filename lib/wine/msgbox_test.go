package wine

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLastMessageBox(t *testing.T) {
	assert.Empty(t, LastMessageBox(nil))
	assert.Empty(t, LastMessageBox([]string{"0108:fixme:something else", `0108:trace:other:f L"text"`}))
	assert.Equal(t, `File s:\a\game.x1 is "corrupt".`+"\nSorry", LastMessageBox([]string{
		`0108:trace:msgbox:MSGBOX_OnInit L"first"`,
		`0108:trace:msgbox:MSGBOX_OnInit L"File s:\\a\\game.x1 is \"corrupt\".\nSorry"`,
		"0108:err:something else",
	}))
}
