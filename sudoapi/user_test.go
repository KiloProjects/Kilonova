package sudoapi

import (
	"net/http"
	"testing"

	"github.com/KiloProjects/kilonova"
	"github.com/stretchr/testify/require"
)

func TestResetUserPasswordRefusesAdmins(t *testing.T) {
	// No repository is set: the refusal must come before anything is written.
	pwd, err := (&BaseAPI{}).ResetUserPassword(t.Context(), &kilonova.UserBrief{ID: 2, Admin: true})
	require.Equal(t, http.StatusBadRequest, kilonova.ErrorCode(err))
	require.Empty(t, pwd)
}
