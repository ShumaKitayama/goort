package agc_test

import (
	"bytes"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ShumaKitayama/goort/tools/internal/agc"
)

func writeTempAGCMultiPkg(t *testing.T, modName string, files map[string]string) string {
	t.Helper()
	ws := t.TempDir()
	repoRoot, _ := filepath.Abs(filepath.Join("..", "..", ".."))
	goMod := "module " + modName + "\n\ngo 1.27.4\n\nrequire github.com/ShumaKitayama/goort v0.0.0\n\nreplace github.com/ShumaKitayama/goort => " + repoRoot + "\n"
	if err := os.WriteFile(filepath.Join(ws, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}
	for rel, content := range files {
		full := filepath.Join(ws, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return ws
}

func assertAllProjectionsMatchFresh(t *testing.T, ws string) {
	t.Helper()
	inc, _ := agc.AnalyzeIncremental(ws, []string{"./..."}, nil, agc.IncrementalOptions{})
	fresh := agc.Analyze(ws, []string{"./..."}, nil)
	if inc.LoadErr != nil || fresh.LoadErr != nil {
		t.Fatalf("loadErr mismatch: inc=%v fresh=%v", inc.LoadErr, fresh.LoadErr)
	}
	ib, err := json.Marshal(inc.Contract, json.Deterministic(true))
	if err != nil {
		t.Fatal(err)
	}
	fb, err := json.Marshal(fresh.Contract, json.Deterministic(true))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(ib, fb) {
		t.Fatalf("ContractProjection mismatch:\ninc:   %s\nfresh: %s", string(ib), string(fb))
	}
	isb, _ := json.Marshal(inc.Structure, json.Deterministic(true))
	fsb, _ := json.Marshal(fresh.Structure, json.Deterministic(true))
	if !bytes.Equal(isb, fsb) {
		t.Fatalf("StructureProjection mismatch:\ninc:   %s\nfresh: %s", string(isb), string(fsb))
	}
	ieb, _ := json.Marshal(inc.Evidence, json.Deterministic(true))
	feb, _ := json.Marshal(fresh.Evidence, json.Deterministic(true))
	if !bytes.Equal(ieb, feb) {
		t.Fatalf("EvidenceProjection mismatch:\ninc:   %s\nfresh: %s", string(ieb), string(feb))
	}
}

func TestP1a0_E01_LeafMidApiTagChange(t *testing.T) {
	ws := writeTempAGCMultiPkg(t, "example.com/e01", map[string]string{
		"leaf/leaf.go": "package leaf\ntype Leaf struct {\n\tVal string `json:\"value\" goort:\"non_sensitive\"`\n}\n",
		"mid/mid.go":   "package mid\nimport \"example.com/e01/leaf\"\ntype Middle struct {\n\tItem leaf.Leaf `json:\"item\" goort:\"non_sensitive\"`\n}\n",
		"api/app.go":   "package api\nimport (\n\t\"context\"\n\tg \"github.com/ShumaKitayama/goort\"\n\t\"example.com/e01/mid\"\n)\ntype Out struct {\n\tData mid.Middle `json:\"data\" goort:\"non_sensitive\"`\n}\nfunc Get(context.Context, g.NoInput) (Out, error) { return Out{}, nil }\nfunc NewApp() (*g.App, error) {\n\treturn g.New(g.Options{AppID: \"e01-api\"}, g.PublicGet(g.PublicSpec{ID: \"e01.get\", Path: \"/e01\"}, Get))\n}\n",
	})
	assertAllProjectionsMatchFresh(t, ws)

	if err := os.WriteFile(filepath.Join(ws, "leaf", "leaf.go"), []byte("package leaf\ntype Leaf struct {\n\tVal string `json:\"other\" goort:\"non_sensitive\"`\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	assertAllProjectionsMatchFresh(t, ws)
}

func TestP1a0_E02_FourLevelDiamondSharedDTO(t *testing.T) {
	ws := writeTempAGCMultiPkg(t, "example.com/e02", map[string]string{
		"leaf/leaf.go": "package leaf\ntype Code struct {\n\tV string `json:\"code_v1\" goort:\"non_sensitive\"`\n}\n",
		"mida/mida.go": "package mida\nimport \"example.com/e02/leaf\"\ntype A struct {\n\tC leaf.Code `json:\"a\" goort:\"non_sensitive\"`\n}\n",
		"midb/midb.go": "package midb\nimport \"example.com/e02/leaf\"\ntype B struct {\n\tC leaf.Code `json:\"b\" goort:\"non_sensitive\"`\n}\n",
		"svc/svc.go":   "package svc\nimport (\n\t\"example.com/e02/mida\"\n\t\"example.com/e02/midb\"\n)\ntype SvcOut struct {\n\tA mida.A `json:\"a\" goort:\"non_sensitive\"`\n\tB midb.B `json:\"b\" goort:\"non_sensitive\"`\n}\n",
		"api/app.go":   "package api\nimport (\n\t\"context\"\n\tg \"github.com/ShumaKitayama/goort\"\n\t\"example.com/e02/svc\"\n)\nfunc Get(context.Context, g.NoInput) (svc.SvcOut, error) { return svc.SvcOut{}, nil }\nfunc NewApp() (*g.App, error) {\n\treturn g.New(g.Options{AppID: \"e02-api\"}, g.PublicGet(g.PublicSpec{ID: \"e02.get\", Path: \"/e02\"}, Get))\n}\n",
	})
	assertAllProjectionsMatchFresh(t, ws)

	if err := os.WriteFile(filepath.Join(ws, "leaf", "leaf.go"), []byte("package leaf\ntype Code struct {\n\tV string `json:\"code_v2\" goort:\"non_sensitive\"`\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	assertAllProjectionsMatchFresh(t, ws)
}

func TestP1a0_E03_AliasNestedSliceElement(t *testing.T) {
	ws := writeTempAGCMultiPkg(t, "example.com/e03", map[string]string{
		"leaf/leaf.go": "package leaf\ntype Tag = string\ntype Item struct {\n\tName Tag `json:\"name_a\" goort:\"non_sensitive\"`\n}\n",
		"mid/mid.go":   "package mid\nimport \"example.com/e03/leaf\"\ntype Box struct {\n\tItems []leaf.Item `json:\"items\" goort:\"non_sensitive\"`\n}\n",
		"api/app.go":   "package api\nimport (\n\t\"context\"\n\tg \"github.com/ShumaKitayama/goort\"\n\t\"example.com/e03/mid\"\n)\nfunc Get(context.Context, g.NoInput) (mid.Box, error) { return mid.Box{}, nil }\nfunc NewApp() (*g.App, error) {\n\treturn g.New(g.Options{AppID: \"e03-api\"}, g.PublicGet(g.PublicSpec{ID: \"e03.get\", Path: \"/e03\"}, Get))\n}\n",
	})
	assertAllProjectionsMatchFresh(t, ws)

	if err := os.WriteFile(filepath.Join(ws, "leaf", "leaf.go"), []byte("package leaf\ntype Tag = string\ntype Item struct {\n\tName Tag `json:\"name_b\" goort:\"non_sensitive\"`\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	assertAllProjectionsMatchFresh(t, ws)
}

func TestP1a0_E04_CorruptCacheFallback(t *testing.T) {
	ws := writeTempAGCMultiPkg(t, "example.com/e04", map[string]string{
		"api/app.go": "package api\nimport (\n\t\"context\"\n\tg \"github.com/ShumaKitayama/goort\"\n)\ntype Out struct {\n\tOK string `json:\"ok\" goort:\"non_sensitive\"`\n}\nfunc Get(context.Context, g.NoInput) (Out, error) { return Out{OK: \"ok\"}, nil }\nfunc NewApp() (*g.App, error) {\n\treturn g.New(g.Options{AppID: \"e04-api\"}, g.PublicGet(g.PublicSpec{ID: \"e04.get\", Path: \"/e04\"}, Get))\n}\n",
	})
	assertAllProjectionsMatchFresh(t, ws)

	// Corrupt cache v2 files
	cacheDir := filepath.Join(ws, ".goort", "cache", "v2")
	_ = filepath.WalkDir(cacheDir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".json") {
			_ = os.WriteFile(p, []byte("{corrupt"), 0o644)
		}
		return nil
	})
	assertAllProjectionsMatchFresh(t, ws)
}

func TestP1a0_E05_SameSizeRestoredMtimeEdit(t *testing.T) {
	leafSrc1 := "package leaf\ntype Leaf struct {\n\tVal string `json:\"aaaa\" goort:\"non_sensitive\"`\n}\n"
	leafSrc2 := "package leaf\ntype Leaf struct {\n\tVal string `json:\"bbbb\" goort:\"non_sensitive\"`\n}\n"
	if len(leafSrc1) != len(leafSrc2) {
		t.Fatalf("test setup error: lengths differ")
	}
	ws := writeTempAGCMultiPkg(t, "example.com/e05", map[string]string{
		"leaf/leaf.go": leafSrc1,
		"mid/mid.go":   "package mid\nimport \"example.com/e05/leaf\"\ntype Middle struct {\n\tItem leaf.Leaf `json:\"item\" goort:\"non_sensitive\"`\n}\n",
		"api/app.go":   "package api\nimport (\n\t\"context\"\n\tg \"github.com/ShumaKitayama/goort\"\n\t\"example.com/e05/mid\"\n)\nfunc Get(context.Context, g.NoInput) (mid.Middle, error) { return mid.Middle{}, nil }\nfunc NewApp() (*g.App, error) {\n\treturn g.New(g.Options{AppID: \"e05-api\"}, g.PublicGet(g.PublicSpec{ID: \"e05.get\", Path: \"/e05\"}, Get))\n}\n",
	})
	assertAllProjectionsMatchFresh(t, ws)

	leafPath := filepath.Join(ws, "leaf", "leaf.go")
	st, err := os.Stat(leafPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(leafPath, []byte(leafSrc2), 0o644); err != nil {
		t.Fatal(err)
	}
	// Restore exact original mtime (and size is identical)
	if err := os.Chtimes(leafPath, st.ModTime(), st.ModTime()); err != nil {
		t.Fatal(err)
	}
	assertAllProjectionsMatchFresh(t, ws)
}

func TestP1a0_E06_F01_F02_SecurityChangeAndCommentInvariance(t *testing.T) {
	ws := writeTempAGCMultiPkg(t, "example.com/e06", map[string]string{
		"api/app.go": "package api\nimport (\n\t\"context\"\n\tg \"github.com/ShumaKitayama/goort\"\n)\ntype In struct {\n\tBody struct {\n\t\tCount int32 `json:\"count\" goort:\"required,min=1,non_sensitive\"`\n\t}\n}\ntype Out struct {\n\tOK string `json:\"ok\" goort:\"non_sensitive\"`\n}\nfunc Post(context.Context, In) (Out, error) { return Out{OK: \"ok\"}, nil }\nfunc NewApp() (*g.App, error) {\n\treturn g.New(g.Options{AppID: \"e06-api\"}, g.PublicPost(g.PublicSpec{ID: \"e06.post\", Path: \"/e06\"}, Post))\n}\n",
	})
	res1, _ := agc.AnalyzeIncremental(ws, []string{"./..."}, nil, agc.IncrementalOptions{})
	b1, _ := json.Marshal(res1.Contract, json.Deterministic(true))

	// F02: comment + blank line move preserves ContractProjection bytes
	srcCommented := "// header comment\n\npackage api\nimport (\n\t\"context\"\n\tg \"github.com/ShumaKitayama/goort\"\n)\ntype In struct {\n\tBody struct {\n\t\tCount int32 `json:\"count\" goort:\"required,min=1,non_sensitive\"`\n\t}\n}\ntype Out struct {\n\tOK string `json:\"ok\" goort:\"non_sensitive\"`\n}\nfunc Post(context.Context, In) (Out, error) { return Out{OK: \"ok\"}, nil }\nfunc NewApp() (*g.App, error) {\n\treturn g.New(g.Options{AppID: \"e06-api\"}, g.PublicPost(g.PublicSpec{ID: \"e06.post\", Path: \"/e06\"}, Post))\n}\n"
	if err := os.WriteFile(filepath.Join(ws, "api", "app.go"), []byte(srcCommented), 0o644); err != nil {
		t.Fatal(err)
	}
	assertAllProjectionsMatchFresh(t, ws)
	res2, _ := agc.AnalyzeIncremental(ws, []string{"./..."}, nil, agc.IncrementalOptions{})
	b2, _ := json.Marshal(res2.Contract, json.Deterministic(true))
	if !bytes.Equal(b1, b2) {
		t.Fatalf("P1a0-F02: comment/whitespace edit altered ContractProjection bytes")
	}

	// E06: constraint / privacy / auth change reflected
	srcChanged := "package api\nimport (\n\t\"context\"\n\tg \"github.com/ShumaKitayama/goort\"\n)\ntype In struct {\n\tBody struct {\n\t\tCount int32 `json:\"count\" goort:\"required,min=5\"`\n\t}\n}\ntype Out struct {\n\tOK string `json:\"ok\" goort:\"non_sensitive\"`\n}\nfunc Post(context.Context, In) (Out, error) { return Out{OK: \"ok\"}, nil }\nfunc NewApp() (*g.App, error) {\n\treturn g.New(g.Options{AppID: \"e06-api\"}, g.PublicPost(g.PublicSpec{ID: \"e06.post\", Path: \"/e06\"}, Post))\n}\n"
	if err := os.WriteFile(filepath.Join(ws, "api", "app.go"), []byte(srcChanged), 0o644); err != nil {
		t.Fatal(err)
	}
	assertAllProjectionsMatchFresh(t, ws)
}
