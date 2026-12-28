package tests

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"orus.io/orus-io/go-orusapi/testutils"

	"github.com/neper-stars/neper/models"
)

func TestEmailsOfOthers(t *testing.T) {
	log := testutils.GetLogger(t)
	tester := NewAPITester(t, NewAPITesterConfigUpdater(t, &log, true).UpdateConfig)
	defer tester.Close()
	for _, name := range []string{"sessions", "gandalf", "merry_nosession"} {
		tester.LoadFixtureFile("fixtures/" + name + ".json")
	}
	const gandalf, merry = "gandalf@gondor.com", "merry@shire.com"

	for _, who := range []struct {
		nickname, apikey string
		sees             map[string]string
	}{
		{"Merry", "apikeyMerry", map[string]string{"gandalfID": "", "merryID": merry}},
		{"GandalfTheGrey", "apikeyGandalf", map[string]string{"gandalfID": gandalf, "merryID": merry}},
	} {
		tester.SignIn(who.nickname, who.apikey)
		var list []models.UserProfile
		require.Equal(t, http.StatusOK, tester.MustGetJSON("/api/v1/user_profiles", &list))
		seen := map[string]string{}
		for _, profile := range list {
			require.NotEmpty(t, profile.Nickname)
			seen[profile.ID] = profile.Email
		}
		assert.Equal(t, who.sees, seen, who.nickname)
		for id, email := range who.sees {
			var profile models.UserProfile
			require.Equal(t, http.StatusOK, tester.MustGetJSON("/api/v1/user_profiles/"+id, &profile))
			assert.Equal(t, email, profile.Email, "%s reads %s", who.nickname, id)
		}
	}
}
