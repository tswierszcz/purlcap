package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/tswierszcz/purlcap/pkg/eval"
	"github.com/tswierszcz/purlcap/pkg/taxonomy"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot determine caller path")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

func TestCLIEndToEnd(t *testing.T) {
	root := repoRoot(t)

	// validate
	var out bytes.Buffer
	if err := run([]string{"validate", "-root", root}, &out); err != nil {
		t.Fatalf("validate failed: %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "OK: taxonomy") {
		t.Fatalf("unexpected validate output: %s", out.String())
	}

	// stats
	out.Reset()
	if err := run([]string{"stats", "-root", root}, &out); err != nil {
		t.Fatalf("stats failed: %v", err)
	}
	if !strings.Contains(out.String(), "Pairwise overlap profile") {
		t.Fatalf("unexpected stats output: %s", out.String())
	}

	// assess
	out.Reset()
	if err := run([]string{"assess", "-root", root, "maven:org.postgresql:postgresql", "maven:com.h2database:h2"}, &out); err != nil {
		t.Fatalf("assess failed: %v", err)
	}
	if !strings.Contains(out.String(), "non_redundant") {
		t.Fatalf("expected non_redundant for postgres vs h2, got: %s", out.String())
	}

	// build determinism across two temp directories
	dir1 := t.TempDir()
	dir2 := t.TempDir()
	out.Reset()
	if err := run([]string{"build", "-root", root, "-out", dir1}, &out); err != nil {
		t.Fatalf("build 1 failed: %v", err)
	}
	out.Reset()
	if err := run([]string{"build", "-root", root, "-out", dir2}, &out); err != nil {
		t.Fatalf("build 2 failed: %v", err)
	}
	sum1, err := os.ReadFile(filepath.Join(dir1, "SHA256SUMS"))
	if err != nil {
		t.Fatal(err)
	}
	sum2, err := os.ReadFile(filepath.Join(dir2, "SHA256SUMS"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(sum1, sum2) {
		t.Fatalf("build is not deterministic:\n%s\nvs\n%s", sum1, sum2)
	}

	// eval with a generated fixture
	repo, err := taxonomy.LoadRepository(root)
	if err != nil {
		t.Fatal(err)
	}
	pf := eval.PredictionFile{Classifier: "cli-test", Predictions: make([]eval.Prediction, 0)}
	for _, p := range repo.Datasets["maven"].Packages {
		pf.Predictions = append(pf.Predictions, eval.Prediction{
			PackageKey:   p.PackageKey,
			Capabilities: p.Capabilities,
			Role:         p.Role,
		})
	}
	predPath := filepath.Join(t.TempDir(), "preds.json")
	raw, _ := json.Marshal(pf)
	if err := os.WriteFile(predPath, raw, 0644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := run([]string{"eval", "-root", root, "-predictions", predPath}, &out); err != nil {
		t.Fatalf("eval failed: %v", err)
	}
	if !strings.Contains(out.String(), "1.000 / 1.000 / 1.000") {
		t.Fatalf("unexpected eval output: %s", out.String())
	}
}
