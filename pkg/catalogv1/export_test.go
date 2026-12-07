package catalogv1_test

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/tswierszcz/purlcap/pkg/catalogv1"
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

func TestExportSeedDeterministicAndValid(t *testing.T) {
	repo, err := taxonomy.LoadRepository(repoRoot(t))
	if err != nil {
		t.Fatalf("LoadRepository failed: %v", err)
	}
	ds := repo.Datasets["maven"]

	for _, mode := range []catalogv1.ProjectionMode{catalogv1.ModeConservative, catalogv1.ModeRoleSplit, catalogv1.ModeCapability} {
		s1, err := catalogv1.ExportSeed(repo.Taxonomy, ds, mode)
		if err != nil {
			t.Fatalf("ExportSeed(%s) failed: %v", mode, err)
		}
		s2, err := catalogv1.ExportSeed(repo.Taxonomy, ds, mode)
		if err != nil {
			t.Fatalf("ExportSeed(%s) second run failed: %v", mode, err)
		}
		b1, _ := json.Marshal(s1)
		b2, _ := json.Marshal(s2)
		if !bytes.Equal(b1, b2) {
			t.Fatalf("ExportSeed(%s) is not deterministic", mode)
		}
		if strings.Contains(string(b1), ":null") {
			t.Fatalf("ExportSeed(%s) marshaled a null slice", mode)
		}
		if len(s1.Proposals) != len(ds.Packages) {
			t.Fatalf("ExportSeed(%s) expected %d proposals, got %d", mode, len(ds.Packages), len(s1.Proposals))
		}
	}
}

func TestConservativeProjectionPreservesOverlapSafety(t *testing.T) {
	repo, err := taxonomy.LoadRepository(repoRoot(t))
	if err != nil {
		t.Fatalf("LoadRepository failed: %v", err)
	}
	ds := repo.Datasets["maven"]
	seed, err := catalogv1.ExportSeed(repo.Taxonomy, ds, catalogv1.ModeConservative)
	if err != nil {
		t.Fatalf("ExportSeed failed: %v", err)
	}

	keysByPkg := map[string]map[string]bool{}
	for _, p := range seed.Proposals {
		set := map[string]bool{}
		for _, k := range p.CategoryKeys {
			set[k] = true
		}
		keysByPkg[p.PackageKey] = set
	}

	for _, oc := range repo.OverlapCases["maven"].Cases {
		shared := make([]string, 0)
		for k := range keysByPkg[oc.PackageA] {
			if keysByPkg[oc.PackageB][k] {
				shared = append(shared, k)
			}
		}
		switch oc.ExpectedVerdict {
		case taxonomy.VerdictReviewCandidate:
			if len(shared) == 0 {
				t.Errorf("case %q (%s vs %s): expected conservative v1 projection to share a category key, got none",
					oc.ID, oc.PackageA, oc.PackageB)
			}
		case taxonomy.VerdictNonRedundant, taxonomy.VerdictNoSharedCapability:
			if len(shared) > 0 {
				t.Errorf("case %q (%s vs %s): expected conservative v1 projection to prevent false overlap, but shared %v",
					oc.ID, oc.PackageA, oc.PackageB, shared)
			}
		}
	}
}
