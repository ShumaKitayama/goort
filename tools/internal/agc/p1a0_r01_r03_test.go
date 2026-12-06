package agc_test

import (
	"testing"

	"github.com/ShumaKitayama/goort/tools/internal/agc"
)

func TestP1a0_AGC_R01_R03_RejectionsAndDynamicUnknown(t *testing.T) {
	cases := []struct {
		name string
		src  string
		rule string
	}{
		{
			name: "A03 required *string",
			src:  "package api\nimport (\n\t\"context\"\n\tg \"github.com/ShumaKitayama/goort\"\n)\ntype In struct { Body struct { Name *string `json:\"name\" goort:\"required,non_sensitive\"` } }\nfunc Post(context.Context, In) (g.NoContent, error) { return g.NoContent{}, nil }\nfunc NewApp() (*g.App, error) {\n\treturn g.New(g.Options{AppID: \"a03\"}, g.PublicPost(g.PublicSpec{ID: \"a03.post\", Path: \"/a03\"}, Post))\n}\n",
			rule: "GOORT-AGC-003",
		},
		{
			name: "B01 optional int32 min=1",
			src:  "package api\nimport (\n\t\"context\"\n\tg \"github.com/ShumaKitayama/goort\"\n)\ntype In struct { Body struct { N int32 `json:\"n\" goort:\"min=1,non_sensitive\"` } }\nfunc Post(context.Context, In) (g.NoContent, error) { return g.NoContent{}, nil }\nfunc NewApp() (*g.App, error) {\n\treturn g.New(g.Options{AppID: \"b01\"}, g.PublicPost(g.PublicSpec{ID: \"b01.post\", Path: \"/b01\"}, Post))\n}\n",
			rule: "GOORT-AGC-003",
		},
		{
			name: "D01 InteractiveRead with Body",
			src:  "package api\nimport (\n\t\"context\"\n\t\"net/http\"\n\tg \"github.com/ShumaKitayama/goort\"\n)\ntype In struct { Body struct { N string `json:\"n\" goort:\"non_sensitive\"` } }\nfunc Post(context.Context, In) (g.NoContent, error) { return g.NoContent{}, nil }\nfunc NewApp() (*g.App, error) {\n\treturn g.New(g.Options{AppID: \"d01\"}, g.PublicPost(g.PublicSpec{ID: \"d01.post\", Path: \"/d01\", Status: http.StatusNoContent, Profile: g.InteractiveRead}, Post))\n}\n",
			rule: "GOORT-SRE-001",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ws := writeTempAGCMultiPkg(t, "example.com/agcrej", map[string]string{
				"api/app.go": tc.src,
			})
			res := agc.Analyze(ws, []string{"./..."}, nil)
			if res.ExitCode() == 0 {
				t.Fatalf("expected non-zero exit code for %s, got 0", tc.name)
			}
			found := false
			for _, d := range res.Graph.Diagnostics {
				if d.RuleID == tc.rule && d.Severity == agc.SeverityError {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("expected diagnostic %s for %s, got %+v", tc.rule, tc.name, res.Graph.Diagnostics)
			}
		})
	}
}
