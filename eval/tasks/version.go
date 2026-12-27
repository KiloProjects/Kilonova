package tasks

import (
	"github.com/KiloProjects/kilonova/eval"
	"github.com/KiloProjects/kilonova/eval/dispatch"
	"github.com/KiloProjects/kilonova/eval/language"
)

func VersionTask(lang language.GraderLang) dispatch.Task[string] {
	req := &eval.Box2Request{
		RunConfig: &eval.RunConfig{
			EnvToSet:    lang.BuildEnv(),
			Directories: lang.Mounts(),

			WallTimeLimit:  5, // seconds
			OutputPath:     "/box/version.out",
			StderrToStdout: true,
		},

		OutputByteFiles: []string{"/box/version.out"},

		Command: lang.VersionCommand(),
	}
	return dispatch.Task[string]{
		Request: dispatch.Request{Box: req},
		Resolve: func(res dispatch.Result, err error) (string, error) {
			if err != nil {
				return "", err
			}
			data, ok := res.Box.ByteFiles["/box/version.out"]
			if !ok {
				return "???", nil
			}
			return lang.ParseVersion(data), nil
		},
	}
}
