package sudoapi

import (
	"testing"

	"github.com/KiloProjects/kilonova"
)

func TestCanUseRestrictedLanguages(t *testing.T) {
	whitelist := []string{"Alice"}
	for _, tc := range []struct {
		user *kilonova.UserBrief
		want bool
	}{
		{nil, false},
		{&kilonova.UserBrief{ID: 1, Name: "bob"}, false},
		{&kilonova.UserBrief{ID: 2, Name: "bob", Proposer: true}, false},
		{&kilonova.UserBrief{ID: 3, Name: "alice"}, true},
		{&kilonova.UserBrief{ID: 4, Name: "root", Admin: true}, true},
	} {
		if got := canUseRestrictedLanguages(tc.user, whitelist); got != tc.want {
			t.Errorf("canUseRestrictedLanguages(%+v) = %v, want %v", tc.user, got, tc.want)
		}
	}
}
