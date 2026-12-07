// Package taxonomy defines the purlcap v0.1 data model,
// strict loader, validator, and deterministic architectural overlap assessor.
package taxonomy

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

const (
	SchemaVersion = "0.1"
	MaxEvidence   = 20
)

var (
	semverRe     = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
	idSlugRe     = regexp.MustCompile(`^[a-z][a-z0-9-]{1,31}$`)
	productRe    = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,47}$`)
	capIDRe      = regexp.MustCompile(`^[a-z][a-z0-9-]{1,31}\.[a-z][a-z0-9-]{1,47}$`)
	traitKeyRe   = regexp.MustCompile(`^[a-z][a-z0-9_]{1,31}$`)
	v1KeyRe      = regexp.MustCompile(`^public:[a-z][a-z0-9-]{0,55}$`)
	ossRefRe     = regexp.MustCompile(`^(domain|function|layer|role):[a-z0-9-]+$`)
	caseIDRe     = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{2,63}$`)
	validEco     = map[string]bool{
		"maven":    true,
		"pypi":     true,
		"npm":      true,
		"golang":   true,
		"cargo":    true,
		"nuget":    true,
		"gem":      true,
		"composer": true,
	}
	validRelType = map[string]bool{
		"implements": true,
		"extends":    true,
		"bridges":    true,
		"builds_on":  true,
		"bundles":    true,
		"supersedes": true,
	}
	cooperatingRelType = map[string]bool{
		"implements": true,
		"extends":    true,
		"bridges":    true,
		"builds_on":  true,
		"bundles":    true,
	}
	validComparableWithinRole = map[string]bool{
		"yes":     true,
		"caution": true,
		"no":      true,
	}
)

type RolesFile struct {
	SchemaVersion   string    `json:"schema_version"`
	TaxonomyVersion string    `json:"taxonomy_version"`
	Roles           []RoleDef `json:"roles"`
}

type RoleDef struct {
	ID                   string   `json:"id"`
	Name                 string   `json:"name"`
	Definition           string   `json:"definition"`
	ComparableWithinRole string   `json:"comparable_within_role"`
	Examples             []string `json:"examples"`
	Notes                string   `json:"notes,omitempty"`
}

type DomainFile struct {
	SchemaVersion string          `json:"schema_version"`
	Domain        string          `json:"domain"`
	Name          string          `json:"name"`
	Description   string          `json:"description"`
	Capabilities  []CapabilityDef `json:"capabilities"`
}

type ComparabilityRule struct {
	ComparableRoles      []string `json:"comparable_roles"`
	CautionRoles         []string `json:"caution_roles,omitempty"`
	DifferentiatingTraits []string `json:"differentiating_traits,omitempty"`
	CautionOnly          bool     `json:"caution_only,omitempty"`
	Notes                string   `json:"notes"`
}

type CapabilityDef struct {
	ID               string            `json:"id"`
	Name             string            `json:"name"`
	Definition       string            `json:"definition"`
	Includes         []string          `json:"includes"`
	Excludes         []string          `json:"excludes"`
	Comparability    ComparabilityRule `json:"comparability"`
	V1Key            string            `json:"v1_key"`
	LegacyCategories []string          `json:"legacy_categories,omitempty"`
	OSSTaxonomyRefs  []string          `json:"oss_taxonomy_refs,omitempty"`
}

type Evidence struct {
	URL     string `json:"url"`
	Summary string `json:"summary"`
}

type Relation struct {
	Type   string `json:"type"`
	Target string `json:"target"`
}

type PackageRecord struct {
	PackageKey   string            `json:"package_key"`
	Product      string            `json:"product"`
	Capabilities []string          `json:"capabilities"`
	Role         string            `json:"role"`
	Traits       map[string]string `json:"traits,omitempty"`
	Relations    []Relation        `json:"relations,omitempty"`
	ReviewState  string            `json:"review_state"`
	ReviewedBy   string            `json:"reviewed_by"`
	ReviewedAt   string            `json:"reviewed_at"`
	Evidence     []Evidence        `json:"evidence"`
	Notes        string            `json:"notes,omitempty"`
}

type Dataset struct {
	SchemaVersion   string          `json:"schema_version"`
	TaxonomyVersion string          `json:"taxonomy_version"`
	Ecosystem       string          `json:"ecosystem"`
	Description     string          `json:"description"`
	Packages        []PackageRecord `json:"packages"`
}

type OverlapCasesFile struct {
	SchemaVersion string        `json:"schema_version"`
	Ecosystem     string        `json:"ecosystem"`
	Cases         []OverlapCase `json:"cases"`
}

type OverlapCase struct {
	ID                 string `json:"id"`
	PackageA           string `json:"package_a"`
	PackageB           string `json:"package_b"`
	ExpectedVerdict    string `json:"expected_verdict"`
	ExpectedReasonCode string `json:"expected_reason_code,omitempty"`
	Rationale          string `json:"rationale"`
}

// Taxonomy is the compiled, indexed in-memory view of roles and capability domains.
type Taxonomy struct {
	SchemaVersion   string                    `json:"schema_version"`
	TaxonomyVersion string                    `json:"taxonomy_version"`
	Roles           []RoleDef                 `json:"roles"`
	Domains         []DomainFile              `json:"domains"`
	roleByID        map[string]RoleDef
	capByID         map[string]CapabilityDef
}

// Repository bundles the taxonomy together with datasets and overlap test cases.
type Repository struct {
	Taxonomy     *Taxonomy
	Datasets     map[string]*Dataset
	OverlapCases map[string]*OverlapCasesFile
}

// DecodeStrict decodes a single JSON value while rejecting unknown fields and trailing data.
func DecodeStrict(data []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return errors.New("unexpected trailing JSON content")
	}
	return nil
}

// LoadRepository reads taxonomy/, datasets/, and overlap_cases.json from rootDir.
func LoadRepository(rootDir string) (*Repository, error) {
	tax, err := LoadTaxonomy(filepath.Join(rootDir, "taxonomy"))
	if err != nil {
		return nil, err
	}

	repo := &Repository{
		Taxonomy:     tax,
		Datasets:     map[string]*Dataset{},
		OverlapCases: map[string]*OverlapCasesFile{},
	}

	datasetsDir := filepath.Join(rootDir, "datasets")
	entries, err := os.ReadDir(datasetsDir)
	if err != nil {
		return nil, fmt.Errorf("read datasets dir: %w", err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		eco := entry.Name()
		pkgPath := filepath.Join(datasetsDir, eco, "packages.json")
		raw, err := os.ReadFile(pkgPath)
		if err != nil {
			return nil, fmt.Errorf("read dataset %s: %w", pkgPath, err)
		}
		var ds Dataset
		if err := DecodeStrict(raw, &ds); err != nil {
			return nil, fmt.Errorf("decode dataset %s: %w", pkgPath, err)
		}
		if ds.Packages == nil {
			ds.Packages = make([]PackageRecord, 0)
		}
		repo.Datasets[eco] = &ds

		casesPath := filepath.Join(datasetsDir, eco, "overlap_cases.json")
		if rawCases, err := os.ReadFile(casesPath); err == nil {
			var cf OverlapCasesFile
			if err := DecodeStrict(rawCases, &cf); err != nil {
				return nil, fmt.Errorf("decode overlap cases %s: %w", casesPath, err)
			}
			if cf.Cases == nil {
				cf.Cases = make([]OverlapCase, 0)
			}
			repo.OverlapCases[eco] = &cf
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("read overlap cases %s: %w", casesPath, err)
		}
	}

	return repo, nil
}

// LoadTaxonomy reads roles.json and capabilities/*.json from taxonomyDir on disk.
func LoadTaxonomy(taxonomyDir string) (*Taxonomy, error) {
	return LoadTaxonomyFS(os.DirFS(taxonomyDir), ".")
}

// LoadTaxonomyFS reads roles.json and capabilities/*.json from any fs.FS (such as embed.FS).
func LoadTaxonomyFS(fsys fs.FS, dir string) (*Taxonomy, error) {
	rolesPath := path.Join(dir, "roles.json")
	rolesRaw, err := fs.ReadFile(fsys, rolesPath)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", rolesPath, err)
	}
	var rf RolesFile
	if err := DecodeStrict(rolesRaw, &rf); err != nil {
		return nil, fmt.Errorf("decode %s: %w", rolesPath, err)
	}

	capDir := path.Join(dir, "capabilities")
	capEntries, err := fs.ReadDir(fsys, capDir)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", capDir, err)
	}

	domains := make([]DomainFile, 0, len(capEntries))
	for _, entry := range capEntries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		capPath := path.Join(capDir, entry.Name())
		raw, err := fs.ReadFile(fsys, capPath)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", capPath, err)
		}
		var df DomainFile
		if err := DecodeStrict(raw, &df); err != nil {
			return nil, fmt.Errorf("decode %s: %w", capPath, err)
		}
		domains = append(domains, df)
	}

	slices.SortFunc(domains, func(a, b DomainFile) int {
		return strings.Compare(a.Domain, b.Domain)
	})
	for i := range domains {
		slices.SortFunc(domains[i].Capabilities, func(a, b CapabilityDef) int {
			return strings.Compare(a.ID, b.ID)
		})
	}

	tax := &Taxonomy{
		SchemaVersion:   rf.SchemaVersion,
		TaxonomyVersion: rf.TaxonomyVersion,
		Roles:           rf.Roles,
		Domains:         domains,
	}
	tax.reindex()
	return tax, nil
}

func (t *Taxonomy) reindex() {
	t.roleByID = make(map[string]RoleDef, len(t.Roles))
	for _, r := range t.Roles {
		t.roleByID[r.ID] = r
	}
	t.capByID = make(map[string]CapabilityDef)
	for _, d := range t.Domains {
		for _, c := range d.Capabilities {
			t.capByID[c.ID] = c
		}
	}
}

func (t *Taxonomy) Role(id string) (RoleDef, bool) {
	r, ok := t.roleByID[id]
	return r, ok
}

func (t *Taxonomy) Capability(id string) (CapabilityDef, bool) {
	c, ok := t.capByID[id]
	return c, ok
}

func (t *Taxonomy) AllCapabilities() []CapabilityDef {
	out := make([]CapabilityDef, 0, len(t.capByID))
	for _, d := range t.Domains {
		out = append(out, d.Capabilities...)
	}
	slices.SortFunc(out, func(a, b CapabilityDef) int { return strings.Compare(a.ID, b.ID) })
	return out
}

// ValidPackageKey checks canonical version-independent package key format
// across supported ecosystems (<ecosystem>:<namespace>:<name>).
// Ecosystems without mandatory namespaces (e.g. pypi, cargo, npm unscoped)
// use an empty namespace segment (e.g. pypi::requests, npm::axios).
func ValidPackageKey(key string) bool {
	if len(key) == 0 || len(key) > 512 {
		return false
	}
	if strings.ContainsFunc(key, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return false
	}
	parts := strings.Split(key, ":")
	if len(parts) != 3 {
		return false
	}
	eco, ns, name := parts[0], parts[1], parts[2]
	if !validEco[eco] || name == "" {
		return false
	}
	if eco == "maven" {
		return ns != "" && !strings.ContainsAny(ns+name, "/\\")
	}
	return !strings.Contains(name, "\\") && !strings.Contains(ns, "\\")
}

// ValidMavenPackageKey enforces Shelfmark catalogprotocol v1 Maven package key rules.
func ValidMavenPackageKey(key string) bool {
	return strings.HasPrefix(key, "maven:") && ValidPackageKey(key)
}

// ValidEvidenceURL enforces Shelfmark catalogprotocol HTTPS URL rules (no query string, no userinfo).
func ValidEvidenceURL(raw string) bool {
	if len(raw) == 0 || len(raw) > 2000 {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.RawQuery == ""
}

// Validate checks every structural, referential, and policy invariant across the repository.
func (r *Repository) Validate() []error {
	var errs []error
	errs = append(errs, r.Taxonomy.Validate()...)

	for eco, ds := range r.Datasets {
		errs = append(errs, r.Taxonomy.ValidateDataset(eco, ds)...)
		if cf, ok := r.OverlapCases[eco]; ok {
			errs = append(errs, r.Taxonomy.ValidateOverlapCases(eco, ds, cf)...)
		}
	}
	return errs
}

func (t *Taxonomy) Validate() []error {
	var errs []error
	if t.SchemaVersion != SchemaVersion {
		errs = append(errs, fmt.Errorf("taxonomy schema_version must be %q, got %q", SchemaVersion, t.SchemaVersion))
	}
	if !semverRe.MatchString(t.TaxonomyVersion) {
		errs = append(errs, fmt.Errorf("taxonomy_version %q is not valid semver", t.TaxonomyVersion))
	}
	if len(t.Roles) == 0 {
		errs = append(errs, errors.New("taxonomy must define at least one role"))
	}

	seenRole := map[string]bool{}
	seenRoleName := map[string]bool{}
	for _, role := range t.Roles {
		if !idSlugRe.MatchString(role.ID) {
			errs = append(errs, fmt.Errorf("invalid role id %q", role.ID))
		}
		if seenRole[role.ID] {
			errs = append(errs, fmt.Errorf("duplicate role id %q", role.ID))
		}
		seenRole[role.ID] = true
		if strings.TrimSpace(role.Name) == "" {
			errs = append(errs, fmt.Errorf("role %q missing name", role.ID))
		}
		if seenRoleName[role.Name] {
			errs = append(errs, fmt.Errorf("duplicate role name %q", role.Name))
		}
		seenRoleName[role.Name] = true
		if len(strings.TrimSpace(role.Definition)) < 10 {
			errs = append(errs, fmt.Errorf("role %q definition is too short", role.ID))
		}
		if !validComparableWithinRole[role.ComparableWithinRole] {
			errs = append(errs, fmt.Errorf("role %q has invalid comparable_within_role %q", role.ID, role.ComparableWithinRole))
		}
		if len(role.Examples) == 0 {
			errs = append(errs, fmt.Errorf("role %q must include at least one example", role.ID))
		}
	}

	if len(t.Domains) == 0 {
		errs = append(errs, errors.New("taxonomy must define at least one capability domain"))
	}

	seenDomain := map[string]bool{}
	seenCap := map[string]bool{}
	seenCapName := map[string]bool{}
	seenV1Key := map[string]bool{}

	for _, dom := range t.Domains {
		if dom.SchemaVersion != SchemaVersion {
			errs = append(errs, fmt.Errorf("domain %q schema_version must be %q", dom.Domain, SchemaVersion))
		}
		if !idSlugRe.MatchString(dom.Domain) {
			errs = append(errs, fmt.Errorf("invalid domain id %q", dom.Domain))
		}
		if seenDomain[dom.Domain] {
			errs = append(errs, fmt.Errorf("duplicate domain %q", dom.Domain))
		}
		seenDomain[dom.Domain] = true
		if len(dom.Capabilities) == 0 {
			errs = append(errs, fmt.Errorf("domain %q must define at least one capability", dom.Domain))
		}
		for _, c := range dom.Capabilities {
			if !capIDRe.MatchString(c.ID) {
				errs = append(errs, fmt.Errorf("invalid capability id %q", c.ID))
			}
			if !strings.HasPrefix(c.ID, dom.Domain+".") {
				errs = append(errs, fmt.Errorf("capability %q does not match domain prefix %q", c.ID, dom.Domain))
			}
			if seenCap[c.ID] {
				errs = append(errs, fmt.Errorf("duplicate capability id %q", c.ID))
			}
			seenCap[c.ID] = true
			if strings.TrimSpace(c.Name) == "" || len(c.Name) > 120 {
				errs = append(errs, fmt.Errorf("capability %q has invalid name", c.ID))
			}
			if seenCapName[c.Name] {
				errs = append(errs, fmt.Errorf("duplicate capability name %q", c.Name))
			}
			seenCapName[c.Name] = true
			if len(strings.TrimSpace(c.Definition)) < 10 {
				errs = append(errs, fmt.Errorf("capability %q definition is too short", c.ID))
			}
			if len(c.Includes) == 0 {
				errs = append(errs, fmt.Errorf("capability %q must include at least one include example", c.ID))
			}
			if len(c.Excludes) == 0 {
				errs = append(errs, fmt.Errorf("capability %q must include at least one exclude boundary", c.ID))
			}
			if !v1KeyRe.MatchString(c.V1Key) {
				errs = append(errs, fmt.Errorf("capability %q has invalid v1_key %q", c.ID, c.V1Key))
			}
			if seenV1Key[c.V1Key] {
				errs = append(errs, fmt.Errorf("duplicate v1_key %q on capability %q", c.V1Key, c.ID))
			}
			seenV1Key[c.V1Key] = true
			if len(strings.TrimSpace(c.Comparability.Notes)) < 5 {
				errs = append(errs, fmt.Errorf("capability %q missing comparability notes", c.ID))
			}
			for _, roleID := range c.Comparability.ComparableRoles {
				if !seenRole[roleID] {
					errs = append(errs, fmt.Errorf("capability %q references unknown comparable role %q", c.ID, roleID))
				}
			}
			for _, roleID := range c.Comparability.CautionRoles {
				if !seenRole[roleID] {
					errs = append(errs, fmt.Errorf("capability %q references unknown caution role %q", c.ID, roleID))
				}
			}
			for _, trait := range c.Comparability.DifferentiatingTraits {
				if !traitKeyRe.MatchString(trait) {
					errs = append(errs, fmt.Errorf("capability %q has invalid differentiating trait %q", c.ID, trait))
				}
			}
			for _, ref := range c.OSSTaxonomyRefs {
				if !ossRefRe.MatchString(ref) {
					errs = append(errs, fmt.Errorf("capability %q has invalid oss_taxonomy_ref %q", c.ID, ref))
				}
			}
		}
	}

	return errs
}

func (t *Taxonomy) ValidateDataset(expectedEcosystem string, ds *Dataset) []error {
	var errs []error
	if ds.SchemaVersion != SchemaVersion {
		errs = append(errs, fmt.Errorf("dataset %s schema_version must be %q", expectedEcosystem, SchemaVersion))
	}
	if ds.TaxonomyVersion != t.TaxonomyVersion {
		errs = append(errs, fmt.Errorf("dataset %s taxonomy_version %q does not match taxonomy %q", expectedEcosystem, ds.TaxonomyVersion, t.TaxonomyVersion))
	}
	if ds.Ecosystem != expectedEcosystem {
		errs = append(errs, fmt.Errorf("dataset ecosystem %q does not match directory %q", ds.Ecosystem, expectedEcosystem))
	}
	if len(ds.Packages) == 0 {
		errs = append(errs, fmt.Errorf("dataset %s must contain at least one package", expectedEcosystem))
	}

	pkgByKey := make(map[string]PackageRecord, len(ds.Packages))
	for _, p := range ds.Packages {
		if !ValidPackageKey(p.PackageKey) {
			errs = append(errs, fmt.Errorf("invalid package_key %q", p.PackageKey))
		}
		if !productRe.MatchString(p.Product) {
			errs = append(errs, fmt.Errorf("package %q has invalid product %q", p.PackageKey, p.Product))
		}
		if !strings.HasPrefix(p.PackageKey, ds.Ecosystem+":") {
			errs = append(errs, fmt.Errorf("package_key %q does not match ecosystem %q", p.PackageKey, ds.Ecosystem))
		}
		if _, dup := pkgByKey[p.PackageKey]; dup {
			errs = append(errs, fmt.Errorf("duplicate package_key %q", p.PackageKey))
		}
		pkgByKey[p.PackageKey] = p

		if _, ok := t.Role(p.Role); !ok {
			errs = append(errs, fmt.Errorf("package %q references unknown role %q", p.PackageKey, p.Role))
		}
		seenCap := map[string]bool{}
		for _, capID := range p.Capabilities {
			if _, ok := t.Capability(capID); !ok {
				errs = append(errs, fmt.Errorf("package %q references unknown capability %q", p.PackageKey, capID))
			}
			if seenCap[capID] {
				errs = append(errs, fmt.Errorf("package %q lists duplicate capability %q", p.PackageKey, capID))
			}
			seenCap[capID] = true
		}
		for k, v := range p.Traits {
			if !traitKeyRe.MatchString(k) || strings.TrimSpace(v) == "" || len(v) > 100 {
				errs = append(errs, fmt.Errorf("package %q has invalid trait %q=%q", p.PackageKey, k, v))
			}
		}
		if p.ReviewState != "reviewed" && p.ReviewState != "draft" {
			errs = append(errs, fmt.Errorf("package %q has invalid review_state %q", p.PackageKey, p.ReviewState))
		}
		if strings.TrimSpace(p.ReviewedBy) == "" || len(p.ReviewedBy) > 200 {
			errs = append(errs, fmt.Errorf("package %q has invalid reviewed_by", p.PackageKey))
		}
		if _, err := time.Parse("2006-01-02", p.ReviewedAt); err != nil {
			errs = append(errs, fmt.Errorf("package %q has invalid reviewed_at %q (expected YYYY-MM-DD)", p.PackageKey, p.ReviewedAt))
		}
		if len(p.Evidence) == 0 || len(p.Evidence) > MaxEvidence {
			errs = append(errs, fmt.Errorf("package %q must have 1..%d evidence items", p.PackageKey, MaxEvidence))
		}
		for _, ev := range p.Evidence {
			if !ValidEvidenceURL(ev.URL) {
				errs = append(errs, fmt.Errorf("package %q has invalid evidence URL %q (must be https without query string)", p.PackageKey, ev.URL))
			}
			if len(strings.TrimSpace(ev.Summary)) < 5 || len(ev.Summary) > 2000 {
				errs = append(errs, fmt.Errorf("package %q has invalid evidence summary", p.PackageKey))
			}
		}
	}

	// Second pass: validate relation targets and types.
	for _, p := range ds.Packages {
		for _, rel := range p.Relations {
			if !validRelType[rel.Type] {
				errs = append(errs, fmt.Errorf("package %q has invalid relation type %q", p.PackageKey, rel.Type))
			}
			if !ValidPackageKey(rel.Target) {
				errs = append(errs, fmt.Errorf("package %q has invalid relation target %q", p.PackageKey, rel.Target))
			}
			if rel.Target == p.PackageKey {
				errs = append(errs, fmt.Errorf("package %q has self-referencing relation", p.PackageKey))
			}
			if _, ok := pkgByKey[rel.Target]; !ok {
				errs = append(errs, fmt.Errorf("package %q relation %s targets unknown dataset package %q", p.PackageKey, rel.Type, rel.Target))
			}
		}
	}

	return errs
}

func (t *Taxonomy) ValidateOverlapCases(eco string, ds *Dataset, cf *OverlapCasesFile) []error {
	var errs []error
	if cf.SchemaVersion != SchemaVersion {
		errs = append(errs, fmt.Errorf("overlap_cases %s schema_version must be %q", eco, SchemaVersion))
	}
	if cf.Ecosystem != eco {
		errs = append(errs, fmt.Errorf("overlap_cases ecosystem %q does not match %q", cf.Ecosystem, eco))
	}
	pkgByKey := ds.Index()
	seenID := map[string]bool{}
	for _, c := range cf.Cases {
		if !caseIDRe.MatchString(c.ID) {
			errs = append(errs, fmt.Errorf("invalid overlap case id %q", c.ID))
		}
		if seenID[c.ID] {
			errs = append(errs, fmt.Errorf("duplicate overlap case id %q", c.ID))
		}
		seenID[c.ID] = true
		pkgA, okA := pkgByKey[c.PackageA]
		if !okA {
			errs = append(errs, fmt.Errorf("overlap case %q references unknown package_a %q", c.ID, c.PackageA))
			continue
		}
		pkgB, okB := pkgByKey[c.PackageB]
		if !okB {
			errs = append(errs, fmt.Errorf("overlap case %q references unknown package_b %q", c.ID, c.PackageB))
			continue
		}
		got := t.AssessOverlap(pkgA, pkgB)
		if got.Verdict != c.ExpectedVerdict {
			errs = append(errs, fmt.Errorf("overlap case %q (%s vs %s): expected verdict %q, got %q (%s: %s)",
				c.ID, c.PackageA, c.PackageB, c.ExpectedVerdict, got.Verdict, got.ReasonCode, got.Explanation))
		}
		if c.ExpectedReasonCode != "" && got.ReasonCode != c.ExpectedReasonCode {
			errs = append(errs, fmt.Errorf("overlap case %q (%s vs %s): expected reason_code %q, got %q (%s)",
				c.ID, c.PackageA, c.PackageB, c.ExpectedReasonCode, got.ReasonCode, got.Explanation))
		}
	}
	return errs
}

func (d *Dataset) Index() map[string]PackageRecord {
	idx := make(map[string]PackageRecord, len(d.Packages))
	for _, p := range d.Packages {
		idx[p.PackageKey] = p
	}
	return idx
}

// OverlapAssessment explains whether two packages represent an architectural overlap candidate.
type OverlapAssessment struct {
	PackageA           string   `json:"package_a"`
	PackageB           string   `json:"package_b"`
	SharedCapabilities []string `json:"shared_capabilities"`
	Verdict            string   `json:"verdict"`
	ReasonCode         string   `json:"reason_code"`
	Explanation        string   `json:"explanation"`
}

const (
	VerdictReviewCandidate    = "review_candidate"
	VerdictCaution            = "caution"
	VerdictNonRedundant       = "non_redundant"
	VerdictNoSharedCapability = "no_shared_capability"
)

// AssessOverlap applies the normative v0.1 comparability semantics from spec/semantics.md.
func (t *Taxonomy) AssessOverlap(a, b PackageRecord) OverlapAssessment {
	shared := sharedCapabilities(a.Capabilities, b.Capabilities)
	res := OverlapAssessment{
		PackageA:           a.PackageKey,
		PackageB:           b.PackageKey,
		SharedCapabilities: shared,
	}
	if a.PackageKey == b.PackageKey {
		res.Verdict = VerdictNonRedundant
		res.ReasonCode = "same_package"
		res.Explanation = "Identical canonical package key (different versions represent version drift, not package redundancy)."
		return res
	}
	if len(shared) == 0 {
		res.Verdict = VerdictNoSharedCapability
		res.ReasonCode = "no_shared_capability"
		res.Explanation = "Packages do not share any capability in the taxonomy."
		return res
	}

	// 1. Direct cooperating relationship (implements / extends / bridges / builds_on / bundles)
	if relType, dir := findCooperatingRelation(a, b); relType != "" {
		res.Verdict = VerdictNonRedundant
		res.ReasonCode = "cooperating_relation"
		res.Explanation = fmt.Sprintf("Packages have a direct cooperating relation (%s: %s).", relType, dir)
		return res
	}

	supersedes := hasSupersedesRelation(a, b)

	// 2. Same upstream product without a supersedes edge -> sibling modules of one library family.
	if a.Product != "" && a.Product == b.Product && !supersedes {
		res.Verdict = VerdictNonRedundant
		res.ReasonCode = "same_product"
		res.Explanation = fmt.Sprintf("Both packages belong to the same product (%s) without a supersedes migration edge; sibling modules cooperate.", a.Product)
		return res
	}

	// 3. Role mismatch (e.g. api vs implementation, bridge vs implementation, supporting vs implementation)
	if a.Role != b.Role {
		res.Verdict = VerdictNonRedundant
		res.ReasonCode = "different_roles"
		res.Explanation = fmt.Sprintf("Packages have different component roles (%q vs %q) and are structurally complementary.", a.Role, b.Role)
		return res
	}

	// 4. Two supporting packages where one supersedes the other (e.g. Boot 3 vs Boot 4 web starter)
	if a.Role == "supporting" && supersedes {
		res.Verdict = VerdictCaution
		res.ReasonCode = "supporting_generation_migration"
		res.Explanation = fmt.Sprintf("Both packages are supporting modules where one supersedes the other (%s); check framework/stack upgrade alignment rather than assuming competing engines.", a.Product)
		return res
	}

	roleDef, _ := t.Role(a.Role)
	if roleDef.ComparableWithinRole == "no" {
		res.Verdict = VerdictNonRedundant
		res.ReasonCode = "non_comparable_role"
		res.Explanation = fmt.Sprintf("Role %q is non-comparable by default; sibling %s artifacts serve distinct features or integrations.", a.Role, a.Role)
		return res
	}

	// Evaluate per shared capability and pick the strongest signal (review_candidate > caution > non_redundant).
	best := OverlapAssessment{
		PackageA:           a.PackageKey,
		PackageB:           b.PackageKey,
		SharedCapabilities: shared,
		Verdict:            VerdictNonRedundant,
		ReasonCode:         "not_comparable_in_capability",
		Explanation:        "Shared capabilities do not mark this role as comparable.",
	}
	hasBest := false

	for _, capID := range shared {
		capDef, ok := t.Capability(capID)
		if !ok {
			continue
		}
		cand := assessCapabilityPair(capDef, a, b)
		if !hasBest || verdictRank(cand.Verdict) > verdictRank(best.Verdict) ||
			(cand.Verdict == best.Verdict && cand.ReasonCode == "differentiating_trait_mismatch" && best.ReasonCode != "differentiating_trait_mismatch") {
			best.Verdict = cand.Verdict
			best.ReasonCode = cand.ReasonCode
			best.Explanation = cand.Explanation
			hasBest = true
		}
	}
	return best
}

func assessCapabilityPair(capDef CapabilityDef, a, b PackageRecord) OverlapAssessment {
	// Check differentiating traits first (e.g. target_database: postgresql vs h2).
	for _, traitKey := range capDef.Comparability.DifferentiatingTraits {
		va := a.Traits[traitKey]
		vb := b.Traits[traitKey]
		if va != "" && vb != "" && va != vb {
			return OverlapAssessment{
				Verdict:     VerdictNonRedundant,
				ReasonCode:  "differentiating_trait_mismatch",
				Explanation: fmt.Sprintf("Capability %s differentiates on %s (%q vs %q); packages target incompatible backends/protocols.", capDef.ID, traitKey, va, vb),
			}
		}
	}

	// Caution-only capability (e.g. utility.general: Guava vs Commons Lang).
	if capDef.Comparability.CautionOnly && slices.Contains(capDef.Comparability.ComparableRoles, a.Role) {
		return OverlapAssessment{
			Verdict:     VerdictCaution,
			ReasonCode:  "caution_only_capability",
			Explanation: fmt.Sprintf("Capability %s is broad (%s); inspect actual call sites before assuming substitutability.", capDef.ID, capDef.Comparability.Notes),
		}
	}

	// Caution roles (e.g. multiple logging API facades).
	if slices.Contains(capDef.Comparability.CautionRoles, a.Role) {
		return OverlapAssessment{
			Verdict:     VerdictCaution,
			ReasonCode:  "caution_role_overlap",
			Explanation: fmt.Sprintf("Multiple %q packages share %s; verify runtime bridges/routing before treating as duplicate engines.", a.Role, capDef.ID),
		}
	}

	// Comparable role (typically implementation).
	if slices.Contains(capDef.Comparability.ComparableRoles, a.Role) {
		if hasSupersedesRelation(a, b) {
			return OverlapAssessment{
				Verdict:     VerdictReviewCandidate,
				ReasonCode:  "generation_migration_candidate",
				Explanation: fmt.Sprintf("Packages represent different generations of %s (%s); valid migration review candidate.", capDef.ID, a.Role),
			}
		}
		return OverlapAssessment{
			Verdict:     VerdictReviewCandidate,
			ReasonCode:  "comparable_implementations",
			Explanation: fmt.Sprintf("Both packages are %q components for %s with no differentiating trait mismatch; valid candidate for architectural standardization review.", a.Role, capDef.ID),
		}
	}

	return OverlapAssessment{
		Verdict:     VerdictNonRedundant,
		ReasonCode:  "not_comparable_in_capability",
		Explanation: fmt.Sprintf("Role %q is not marked comparable for capability %s.", a.Role, capDef.ID),
	}
}

func sharedCapabilities(a, b []string) []string {
	set := make(map[string]bool, len(a))
	for _, c := range a {
		set[c] = true
	}
	out := make([]string, 0)
	for _, c := range b {
		if set[c] {
			out = append(out, c)
		}
	}
	slices.Sort(out)
	return out
}

func findCooperatingRelation(a, b PackageRecord) (string, string) {
	for _, rel := range a.Relations {
		if rel.Target == b.PackageKey && cooperatingRelType[rel.Type] {
			return rel.Type, a.PackageKey + " -> " + b.PackageKey
		}
	}
	for _, rel := range b.Relations {
		if rel.Target == a.PackageKey && cooperatingRelType[rel.Type] {
			return rel.Type, b.PackageKey + " -> " + a.PackageKey
		}
	}
	return "", ""
}

func hasSupersedesRelation(a, b PackageRecord) bool {
	for _, rel := range a.Relations {
		if rel.Target == b.PackageKey && rel.Type == "supersedes" {
			return true
		}
	}
	for _, rel := range b.Relations {
		if rel.Target == a.PackageKey && rel.Type == "supersedes" {
			return true
		}
	}
	return false
}

func verdictRank(v string) int {
	switch v {
	case VerdictReviewCandidate:
		return 3
	case VerdictCaution:
		return 2
	case VerdictNonRedundant:
		return 1
	default:
		return 0
	}
}
