// Package catalogv1 compiles the faceted v0.1 taxonomy and dataset into a
// deterministic JSON seed compatible with Shelfmark's catalogctl import and
// catalogprotocol v1 (SchemaVersion 1).
package catalogv1

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/tswierszcz/purlcap/pkg/taxonomy"
)

// ProjectionMode controls how multi-dimensional (capability, role, traits)
// records are projected onto Shelfmark's flat v1 category keys.
type ProjectionMode string

const (
	// ModeConservative is the safest default for Shelfmark v1: comparable
	// implementations (split by differentiating traits) and API facades receive
	// role-safe public:* keys; cooperating non-comparable roles (bridge,
	// extension, foundation, starter, asset, tooling) emit intentionally empty
	// category_keys: [] with evidence so flat v1 overlap detection does not raise
	// false positives.
	ModeConservative ProjectionMode = "conservative"

	// ModeRoleSplit projects every (capability, role[, trait]) combination onto
	// its own public:* key so all packages carry visible labels in Shelfmark v1.
	ModeRoleSplit ProjectionMode = "role-split"

	// ModeCapability projects packages directly to their base capability v1_key.
	ModeCapability ProjectionMode = "capability"
)

// Exact regex from shelfmark/backend/internal/catalogprotocol/release.go.
var shelfmarkV1KeyRe = regexp.MustCompile(`^public:[a-z][a-z0-9-]{0,63}$`)

type Category struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

type Evidence struct {
	URL     string `json:"url"`
	Summary string `json:"summary"`
}

type Proposal struct {
	PackageKey   string     `json:"package_key"`
	CategoryKeys []string   `json:"category_keys"`
	Evidence     []Evidence `json:"evidence"`
}

type Seed struct {
	Categories []Category `json:"categories"`
	Proposals  []Proposal `json:"proposals"`
}

// ExportSeed deterministically projects ds onto a Shelfmark catalogctl v1 seed
// and verifies every exported category and proposal against catalogprotocol v1 limits.
func ExportSeed(tax *taxonomy.Taxonomy, ds *taxonomy.Dataset, mode ProjectionMode) (Seed, error) {
	if mode == "" {
		mode = ModeConservative
	}
	if mode != ModeConservative && mode != ModeRoleSplit && mode != ModeCapability {
		return Seed{}, fmt.Errorf("catalogv1: unsupported projection mode %q", mode)
	}

	catMap := map[string]string{}
	proposals := make([]Proposal, 0, len(ds.Packages))

	pkgs := slices.Clone(ds.Packages)
	slices.SortFunc(pkgs, func(a, b taxonomy.PackageRecord) int {
		return strings.Compare(a.PackageKey, b.PackageKey)
	})

	for _, pkg := range pkgs {
		if pkg.ReviewState != "reviewed" {
			continue
		}
		keys := make([]string, 0, len(pkg.Capabilities))
		seen := map[string]bool{}
		for _, capID := range pkg.Capabilities {
			capDef, ok := tax.Capability(capID)
			if !ok {
				return Seed{}, fmt.Errorf("catalogv1: package %q references unknown capability %q", pkg.PackageKey, capID)
			}
			key, name, emit := projectKey(capDef, pkg, mode)
			if !emit {
				continue
			}
			if !shelfmarkV1KeyRe.MatchString(key) {
				return Seed{}, fmt.Errorf("catalogv1: projected key %q exceeds Shelfmark v1 key syntax", key)
			}
			if existing, exists := catMap[key]; exists && existing != name {
				return Seed{}, fmt.Errorf("catalogv1: key %q label collision (%q vs %q)", key, existing, name)
			}
			catMap[key] = name
			if !seen[key] {
				keys = append(keys, key)
				seen[key] = true
			}
		}
		slices.Sort(keys)

		ev := make([]Evidence, 0, len(pkg.Evidence))
		for _, item := range pkg.Evidence {
			summary := item.Summary
			if len(keys) == 0 && mode == ModeConservative {
				summary = fmt.Sprintf("%s [Role: %s; intentionally ungrouped in flat v1 projection to avoid false overlap.]", strings.TrimSpace(summary), pkg.Role)
			}
			ev = append(ev, Evidence{URL: item.URL, Summary: summary})
		}
		slices.SortFunc(ev, func(a, b Evidence) int {
			if n := strings.Compare(a.URL, b.URL); n != 0 {
				return n
			}
			return strings.Compare(a.Summary, b.Summary)
		})

		proposals = append(proposals, Proposal{
			PackageKey:   pkg.PackageKey,
			CategoryKeys: keys,
			Evidence:     ev,
		})
	}

	cats := make([]Category, 0, len(catMap))
	for k, name := range catMap {
		cats = append(cats, Category{Key: k, Name: name})
	}
	slices.SortFunc(cats, func(a, b Category) int {
		return strings.Compare(a.Key, b.Key)
	})

	seed := Seed{Categories: cats, Proposals: proposals}
	if err := ValidateSeed(seed); err != nil {
		return Seed{}, err
	}
	return seed, nil
}

func projectKey(capDef taxonomy.CapabilityDef, pkg taxonomy.PackageRecord, mode ProjectionMode) (key, name string, emit bool) {
	if mode == ModeCapability {
		return capDef.V1Key, capDef.Name, true
	}

	// Build trait suffix when capability defines differentiating traits present on the package.
	traitSlug, traitLabel := traitSuffix(capDef, pkg)

	if mode == ModeConservative {
		switch pkg.Role {
		case "implementation":
			if !slices.Contains(capDef.Comparability.ComparableRoles, "implementation") {
				return "", "", false
			}
			if traitSlug != "" {
				return capDef.V1Key + "-" + traitSlug, fmt.Sprintf("%s (%s)", capDef.Name, traitLabel), true
			}
			return capDef.V1Key, capDef.Name, true
		case "api":
			if slices.Contains(capDef.Comparability.CautionRoles, "api") || slices.Contains(capDef.Comparability.ComparableRoles, "api") {
				return capDef.V1Key + "-api", capDef.Name + " (API)", true
			}
			return "", "", false
		default:
			// bridge, extension, foundation, starter, asset, tooling stay reviewed-empty in flat v1
			// so Shelfmark v1 never flags cooperating artifacts as redundant.
			return "", "", false
		}
	}

	// ModeRoleSplit
	if pkg.Role == "implementation" {
		if traitSlug != "" {
			return capDef.V1Key + "-" + traitSlug, fmt.Sprintf("%s (%s)", capDef.Name, traitLabel), true
		}
		return capDef.V1Key, capDef.Name, true
	}
	return capDef.V1Key + "-" + pkg.Role, fmt.Sprintf("%s (%s)", capDef.Name, pkg.Role), true
}

func traitSuffix(capDef taxonomy.CapabilityDef, pkg taxonomy.PackageRecord) (slug, label string) {
	if len(capDef.Comparability.DifferentiatingTraits) == 0 {
		return "", ""
	}
	slugs := make([]string, 0, len(capDef.Comparability.DifferentiatingTraits))
	labels := make([]string, 0, len(capDef.Comparability.DifferentiatingTraits))
	for _, tk := range capDef.Comparability.DifferentiatingTraits {
		val := strings.TrimSpace(pkg.Traits[tk])
		if val == "" {
			continue
		}
		slugs = append(slugs, sanitizeSlug(val))
		labels = append(labels, val)
	}
	return strings.Join(slugs, "-"), strings.Join(labels, ", ")
}

func sanitizeSlug(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else if r == '-' || r == '_' || r == ' ' {
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-")
}

// ValidateSeed checks the exact invariants enforced by Shelfmark's catalogprotocol.ValidateData
// and catalogserver.ImportSeed (including unique category names).
func ValidateSeed(seed Seed) error {
	if seed.Categories == nil || seed.Proposals == nil {
		return fmt.Errorf("catalogv1: categories and proposals must be non-nil slices")
	}
	if len(seed.Categories) > 1000 {
		return fmt.Errorf("catalogv1: category count %d exceeds limit 1000", len(seed.Categories))
	}
	if len(seed.Proposals) > 100000 {
		return fmt.Errorf("catalogv1: proposal count %d exceeds limit 100000", len(seed.Proposals))
	}
	seenKey := map[string]bool{}
	seenName := map[string]bool{}
	for _, c := range seed.Categories {
		if !shelfmarkV1KeyRe.MatchString(c.Key) {
			return fmt.Errorf("catalogv1: invalid taxonomy key %q", c.Key)
		}
		if strings.TrimSpace(c.Name) == "" || len(c.Name) > 200 {
			return fmt.Errorf("catalogv1: invalid category name %q for key %q", c.Name, c.Key)
		}
		if seenKey[c.Key] {
			return fmt.Errorf("catalogv1: duplicate category key %q", c.Key)
		}
		if seenName[c.Name] {
			return fmt.Errorf("catalogv1: duplicate category name %q", c.Name)
		}
		seenKey[c.Key] = true
		seenName[c.Name] = true
	}

	seenPkg := map[string]bool{}
	for _, p := range seed.Proposals {
		if !taxonomy.ValidMavenPackageKey(p.PackageKey) {
			return fmt.Errorf("catalogv1: invalid Maven package key %q", p.PackageKey)
		}
		if seenPkg[p.PackageKey] {
			return fmt.Errorf("catalogv1: duplicate package key %q", p.PackageKey)
		}
		seenPkg[p.PackageKey] = true
		if p.CategoryKeys == nil || len(p.CategoryKeys) > 100 {
			return fmt.Errorf("catalogv1: invalid category_keys for %q", p.PackageKey)
		}
		seenCat := map[string]bool{}
		for _, ck := range p.CategoryKeys {
			if !seenKey[ck] {
				return fmt.Errorf("catalogv1: proposal %q references undefined category key %q", p.PackageKey, ck)
			}
			if seenCat[ck] {
				return fmt.Errorf("catalogv1: proposal %q duplicates category key %q", p.PackageKey, ck)
			}
			seenCat[ck] = true
		}
		if len(p.Evidence) == 0 || len(p.Evidence) > taxonomy.MaxEvidence {
			return fmt.Errorf("catalogv1: proposal %q must have 1..%d evidence items", p.PackageKey, taxonomy.MaxEvidence)
		}
		for _, e := range p.Evidence {
			if !taxonomy.ValidEvidenceURL(e.URL) {
				return fmt.Errorf("catalogv1: proposal %q has invalid evidence URL %q", p.PackageKey, e.URL)
			}
			if strings.TrimSpace(e.Summary) == "" || len(e.Summary) > 2000 {
				return fmt.Errorf("catalogv1: proposal %q has invalid evidence summary", p.PackageKey)
			}
		}
	}
	return nil
}
