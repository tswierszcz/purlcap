package eval_test

import (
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

func TestEvaluatePerfectAndDegradedClassifiers(t *testing.T) {
	repo, err := taxonomy.LoadRepository(repoRoot(t))
	if err != nil {
		t.Fatalf("LoadRepository failed: %v", err)
	}
	ds := repo.Datasets["maven"]
	cases := repo.OverlapCases["maven"]

	// 1. Oracle / perfect predictions
	perfect := eval.PredictionFile{Classifier: "oracle", Predictions: make([]eval.Prediction, 0, len(ds.Packages))}
	for _, p := range ds.Packages {
		perfect.Predictions = append(perfect.Predictions, eval.Prediction{
			PackageKey:   p.PackageKey,
			Capabilities: p.Capabilities,
			Role:         p.Role,
		})
	}
	rep := eval.Evaluate(repo.Taxonomy, ds, cases, perfect)
	if rep.MicroF1 != 1.0 || rep.MacroF1 != 1.0 || rep.RoleAccuracy != 1.0 || len(rep.Confusions) != 0 || rep.FalseOverlapCases != 0 {
		t.Fatalf("expected perfect evaluation scores, got %+v", rep)
	}

	// 2. Role-blind classifier (marks everything implementation) should trigger false overlaps
	//    on API/impl and extension/extension pairs, proving the eval harness catches architectural mistakes.
	roleBlind := eval.PredictionFile{Classifier: "role-blind", Predictions: make([]eval.Prediction, 0, len(ds.Packages))}
	for _, p := range ds.Packages {
		roleBlind.Predictions = append(roleBlind.Predictions, eval.Prediction{
			PackageKey:   p.PackageKey,
			Capabilities: p.Capabilities,
			Role:         "implementation",
		})
	}
	repBlind := eval.Evaluate(repo.Taxonomy, ds, cases, roleBlind)
	if repBlind.FalseOverlapCases == 0 {
		t.Fatalf("expected role-blind classifier to cause false overlap cases, got 0")
	}
	if repBlind.RoleAccuracy >= 1.0 {
		t.Fatalf("expected role-blind accuracy < 1.0, got %.3f", repBlind.RoleAccuracy)
	}

	// 3. Abstaining classifier keeps high precision while reporting lower coverage/recall.
	abstaining := eval.PredictionFile{Classifier: "cautious", Predictions: make([]eval.Prediction, 0, len(ds.Packages))}
	for i, p := range ds.Packages {
		if i%2 == 0 {
			abstaining.Predictions = append(abstaining.Predictions, eval.Prediction{
				PackageKey: p.PackageKey,
				Abstained:  true,
			})
		} else {
			abstaining.Predictions = append(abstaining.Predictions, eval.Prediction{
				PackageKey:   p.PackageKey,
				Capabilities: p.Capabilities,
				Role:         p.Role,
			})
		}
	}
	repAbs := eval.Evaluate(repo.Taxonomy, ds, cases, abstaining)
	if repAbs.MicroPrecision != 1.0 {
		t.Fatalf("expected abstaining classifier precision 1.0, got %.3f", repAbs.MicroPrecision)
	}
	if repAbs.CoverageRate >= 0.6 || repAbs.AbstainedPackages == 0 {
		t.Fatalf("expected ~50%% coverage, got %.2f (%d abstained)", repAbs.CoverageRate, repAbs.AbstainedPackages)
	}
}

func TestRenderClassifierPromptContainsAllRolesAndCapabilities(t *testing.T) {
	repo, err := taxonomy.LoadRepository(repoRoot(t))
	if err != nil {
		t.Fatalf("LoadRepository failed: %v", err)
	}
	prompt := eval.RenderClassifierPrompt(repo.Taxonomy)
	for _, r := range repo.Taxonomy.Roles {
		if !strings.Contains(prompt, "`"+r.ID+"`") {
			t.Errorf("prompt missing role %q", r.ID)
		}
	}
	for _, c := range repo.Taxonomy.AllCapabilities() {
		if !strings.Contains(prompt, "`"+c.ID+"`") {
			t.Errorf("prompt missing capability %q", c.ID)
		}
	}
}
