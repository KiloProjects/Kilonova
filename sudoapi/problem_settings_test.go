package sudoapi_test

import (
	"testing"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/sudoapi/sudoapitest"
	"github.com/stretchr/testify/require"
)

func TestProblemSettingsChecker(t *testing.T) {
	env := sudoapitest.New(t, "problem_settings")
	for _, tc := range []struct {
		name     string
		taskType kilonova.TaskType
		checker  bool
		legacy   bool
	}{
		{"checker.cpp", kilonova.TaskTypeBatch, true, false},
		{"Checker.java", kilonova.TaskTypeBatch, true, false},
		{"Checker_Legacy.java", kilonova.TaskTypeBatch, true, true},
		{"Manager.java", kilonova.TaskTypeCommunication, true, false},
		{"Checker.java", kilonova.TaskTypeCommunication, false, false},
		{"MyChecker.java", kilonova.TaskTypeBatch, false, false},
	} {
		t.Run(tc.name+" "+string(tc.taskType), func(t *testing.T) {
			env.Exec(`DELETE FROM attachments;
				WITH a AS (INSERT INTO attachments (name, data, execable) VALUES ('` + tc.name + `', 'x', true) RETURNING id)
				INSERT INTO problem_attachments_m2m (problem_id, attachment_id) SELECT 1, id FROM a`)
			got, err := env.Base.ProblemSettings(env.Ctx(), &kilonova.Problem{ID: 1, TaskType: tc.taskType})
			require.NoError(t, err)
			if tc.checker {
				require.Equal(t, tc.name, got.CheckerName)
				require.Empty(t, got.GraderFiles)
				require.Empty(t, got.LanguageWhitelist)
			} else {
				require.Empty(t, got.CheckerName)
				require.Equal(t, []string{tc.name}, got.GraderFiles)
			}
			require.Equal(t, tc.legacy, got.LegacyChecker)
		})
	}
}
