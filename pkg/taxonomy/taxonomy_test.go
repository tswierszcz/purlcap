package taxonomy_test

import (
	"path/filepath"
	"runtime"
	"testing"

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

func TestRepositoryValidatesAndPassesAllOverlapCases(t *testing.T) {
	repo, err := taxonomy.LoadRepository(repoRoot(t))
	if err != nil {
		t.Fatalf("LoadRepository failed: %v", err)
	}
	if errs := repo.Validate(); len(errs) > 0 {
		for _, e := range errs {
			t.Errorf("validation error: %v", e)
		}
		t.Fatalf("expected 0 validation errors, got %d", len(errs))
	}

	ds := repo.Datasets["maven"]
	if ds == nil || len(ds.Packages) < 90 {
		t.Fatalf("expected rich maven dataset (>=90 packages), got %d", len(ds.Packages))
	}
	cf := repo.OverlapCases["maven"]
	if cf == nil || len(cf.Cases) < 25 {
		t.Fatalf("expected >=25 maven overlap cases, got %d", len(cf.Cases))
	}

	pypi := repo.Datasets["pypi"]
	if pypi == nil || len(pypi.Packages) < 20 {
		t.Fatalf("expected pypi cross-ecosystem dataset (>=20 packages), got %d", len(pypi.Packages))
	}
	pypiCases := repo.OverlapCases["pypi"]
	if pypiCases == nil || len(pypiCases.Cases) < 10 {
		t.Fatalf("expected >=10 pypi overlap cases, got %d", len(pypiCases.Cases))
	}
}

func TestEveryCapabilityCoveredByMavenDataset(t *testing.T) {
	repo, err := taxonomy.LoadRepository(repoRoot(t))
	if err != nil {
		t.Fatalf("LoadRepository failed: %v", err)
	}
	covered := map[string]int{}
	for _, p := range repo.Datasets["maven"].Packages {
		for _, c := range p.Capabilities {
			covered[c]++
		}
	}
	for _, capDef := range repo.Taxonomy.AllCapabilities() {
		if covered[capDef.ID] == 0 {
			t.Errorf("capability %q has zero example packages in datasets/maven/packages.json", capDef.ID)
		}
	}
}

func TestAssessOverlapIsSymmetric(t *testing.T) {
	repo, err := taxonomy.LoadRepository(repoRoot(t))
	if err != nil {
		t.Fatalf("LoadRepository failed: %v", err)
	}
	for eco, ds := range repo.Datasets {
		pkgs := ds.Packages
		for i := 0; i < len(pkgs); i++ {
			for j := i; j < len(pkgs); j++ {
				ab := repo.Taxonomy.AssessOverlap(pkgs[i], pkgs[j])
				ba := repo.Taxonomy.AssessOverlap(pkgs[j], pkgs[i])
				if ab.Verdict != ba.Verdict || ab.ReasonCode != ba.ReasonCode {
					t.Fatalf("[%s] asymmetric overlap for %s vs %s: (%s/%s) != (%s/%s)",
						eco, pkgs[i].PackageKey, pkgs[j].PackageKey,
						ab.Verdict, ab.ReasonCode, ba.Verdict, ba.ReasonCode)
				}
			}
		}
	}
}

func TestCrossEcosystemPackageKeys(t *testing.T) {
	valid := []string{
		"maven:org.slf4j:slf4j-api",
		"pypi::requests",
		"npm::axios",
		"npm:@opentelemetry:api",
		"golang:github.com/gin-gonic:gin",
		"cargo::serde",
		"nuget::Newtonsoft.Json",
	}
	for _, k := range valid {
		if !taxonomy.ValidPackageKey(k) {
			t.Errorf("expected ValidPackageKey(%q) = true", k)
		}
	}
	invalid := []string{
		"",
		"maven::missing-group",
		"unknown::pkg",
		"pypi::has space",
	}
	for _, k := range invalid {
		if taxonomy.ValidPackageKey(k) {
			t.Errorf("expected ValidPackageKey(%q) = false", k)
		}
	}
}

func TestValidationRejectsInvalidRecords(t *testing.T) {
	repo, err := taxonomy.LoadRepository(repoRoot(t))
	if err != nil {
		t.Fatalf("LoadRepository failed: %v", err)
	}

	bad := &taxonomy.Dataset{
		SchemaVersion:   taxonomy.SchemaVersion,
		TaxonomyVersion: repo.Taxonomy.TaxonomyVersion,
		Ecosystem:       "maven",
		Description:     "Negative test fixture",
		Packages: []taxonomy.PackageRecord{
			{
				PackageKey:   "maven:org.example:bad-url",
				Product:      "INVALID PRODUCT",
				Capabilities: []string{"does.not-exist"},
				Role:         "unknown-role",
				ReviewState:  "reviewed",
				ReviewedBy:   "tester",
				ReviewedAt:   "not-a-date",
				Relations:    []taxonomy.Relation{{Type: "extends", Target: "maven:org.example:bad-url"}},
				Evidence:     []taxonomy.Evidence{{URL: "https://example.org/docs?query=forbidden", Summary: "bad"}},
			},
		},
	}

	errs := repo.Taxonomy.ValidateDataset("maven", bad)
	if len(errs) < 7 {
		t.Fatalf("expected at least 7 validation errors for invalid record, got %d: %v", len(errs), errs)
	}
}
