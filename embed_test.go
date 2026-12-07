package purlcap_test

import (
	"testing"

	"github.com/tswierszcz/purlcap"
	"github.com/tswierszcz/purlcap/pkg/eval"
	"github.com/tswierszcz/purlcap/pkg/taxonomy"
)

func TestEmbeddedLoadTaxonomy(t *testing.T) {
	tax, err := purlcap.LoadTaxonomy()
	if err != nil {
		t.Fatalf("LoadTaxonomy failed: %v", err)
	}
	if errs := tax.Validate(); len(errs) > 0 {
		t.Fatalf("embedded taxonomy failed validation: %v", errs)
	}
	if len(tax.Roles) != 4 {
		t.Fatalf("expected 4 roles, got %d", len(tax.Roles))
	}
	if len(tax.AllCapabilities()) < 50 {
		t.Fatalf("expected >=50 capabilities, got %d", len(tax.AllCapabilities()))
	}
	if prompt := eval.RenderClassifierPrompt(tax); len(prompt) < 1000 {
		t.Fatalf("expected non-empty classifier prompt, got %d bytes", len(prompt))
	}

	// Smoke check AssessOverlap directly via embedded taxonomy.
	res := tax.AssessOverlap(
		taxonomy.PackageRecord{PackageKey: "maven:org.postgresql:postgresql", Product: "postgresql-jdbc", Capabilities: []string{"persistence.db-driver"}, Role: "implementation", Traits: map[string]string{"target_database": "postgresql"}},
		taxonomy.PackageRecord{PackageKey: "maven:com.h2database:h2", Product: "h2", Capabilities: []string{"persistence.db-driver"}, Role: "implementation", Traits: map[string]string{"target_database": "h2"}},
	)
	if res.Verdict != taxonomy.VerdictNonRedundant || res.ReasonCode != "differentiating_trait_mismatch" {
		t.Fatalf("unexpected overlap verdict: %+v", res)
	}
}
