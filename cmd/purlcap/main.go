// purlcap validates, compiles, assesses, and evaluates purlcap artifacts.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tswierszcz/purlcap/pkg/catalogv1"
	"github.com/tswierszcz/purlcap/pkg/eval"
	"github.com/tswierszcz/purlcap/pkg/taxonomy"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "purlcap:", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(out, "Usage: purlcap <command> [flags]")
		fmt.Fprintln(out, "")
		fmt.Fprintln(out, "Commands:")
		fmt.Fprintln(out, "  validate   Validate taxonomy, datasets, overlap cases, and Shelfmark v1 export")
		fmt.Fprintln(out, "  build      Compile deterministic dist/ artifacts and SHA256SUMS")
		fmt.Fprintln(out, "  stats      Print coverage summary by domain, role, and comparable groups")
		fmt.Fprintln(out, "  assess     Assess comparability between two Maven package keys")
		fmt.Fprintln(out, "  eval       Score classifier predictions JSON against the reference dataset")
		fmt.Fprintln(out, "  prompt     Print structured classifier prompt reference to stdout")
		return nil
	}

	cmd := args[0]
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	root := fs.String("root", ".", "path to purlcap repository root")
	outDir := fs.String("out", "dist", "output directory for compiled artifacts")
	ecosystem := fs.String("ecosystem", "maven", "dataset ecosystem")
	v1Mode := fs.String("v1-mode", string(catalogv1.ModeConservative), "Shelfmark v1 projection mode: conservative | role-split | capability")
	predFile := fs.String("predictions", "", "path to classifier predictions JSON file")
	jsonOut := fs.Bool("json", false, "output JSON")

	if err := fs.Parse(args[1:]); err != nil {
		return err
	}

	repo, err := taxonomy.LoadRepository(*root)
	if err != nil {
		return err
	}

	switch cmd {
	case "validate":
		return cmdValidate(repo, out)
	case "build":
		return cmdBuild(repo, *outDir, *ecosystem, catalogv1.ProjectionMode(*v1Mode), out)
	case "stats":
		return cmdStats(repo, *ecosystem, out)
	case "assess":
		rest := fs.Args()
		if len(rest) != 2 {
			return errors.New("assess requires two package keys: purlcap assess <pkgA> <pkgB>")
		}
		return cmdAssess(repo, *ecosystem, rest[0], rest[1], *jsonOut, out)
	case "eval":
		if *predFile == "" {
			return errors.New("eval requires -predictions <file>")
		}
		return cmdEval(repo, *ecosystem, *predFile, *jsonOut, out)
	case "prompt":
		_, err := io.WriteString(out, eval.RenderClassifierPrompt(repo.Taxonomy))
		return err
	default:
		return fmt.Errorf("unknown command %q", cmd)
	}
}

func cmdValidate(repo *taxonomy.Repository, out io.Writer) error {
	if errs := repo.Validate(); len(errs) > 0 {
		for _, e := range errs {
			fmt.Fprintln(out, "ERROR:", e)
		}
		return fmt.Errorf("validation failed with %d error(s)", len(errs))
	}

	for eco, ds := range repo.Datasets {
		// Shelfmark catalogprotocol v1 is Maven-only (channel: maven-reviewed).
		if eco != "maven" {
			continue
		}
		for _, mode := range []catalogv1.ProjectionMode{catalogv1.ModeConservative, catalogv1.ModeRoleSplit, catalogv1.ModeCapability} {
			if _, err := catalogv1.ExportSeed(repo.Taxonomy, ds, mode); err != nil {
				return fmt.Errorf("v1 export (%s/%s): %w", eco, mode, err)
			}
		}
	}

	caps := repo.Taxonomy.AllCapabilities()
	pkgCount := 0
	caseCount := 0
	ecos := make([]string, 0, len(repo.Datasets))
	for eco, ds := range repo.Datasets {
		ecos = append(ecos, eco)
		pkgCount += len(ds.Packages)
	}
	slices.Sort(ecos)
	for _, cf := range repo.OverlapCases {
		caseCount += len(cf.Cases)
	}
	fmt.Fprintf(out, "OK: taxonomy v%s (%d roles, %d domains, %d capabilities), ecosystems=%v, %d packages, %d overlap cases, Shelfmark v1 projections valid.\n",
		repo.Taxonomy.TaxonomyVersion, len(repo.Taxonomy.Roles), len(repo.Taxonomy.Domains), len(caps), ecos, pkgCount, caseCount)
	return nil
}

func cmdBuild(repo *taxonomy.Repository, outDir, eco string, v1Mode catalogv1.ProjectionMode, out io.Writer) error {
	if errs := repo.Validate(); len(errs) > 0 {
		return fmt.Errorf("cannot build: validation failed (%v)", errs[0])
	}

	if err := os.MkdirAll(outDir, 0755); err != nil {
		return err
	}

	ver := repo.Taxonomy.TaxonomyVersion
	artifacts := map[string][]byte{}

	taxBytes, err := marshalPretty(repo.Taxonomy)
	if err != nil {
		return err
	}
	artifacts[fmt.Sprintf("taxonomy-%s.json", ver)] = taxBytes

	// Emit normalized datasets for every ecosystem in the repository.
	ecos := make([]string, 0, len(repo.Datasets))
	for name := range repo.Datasets {
		ecos = append(ecos, name)
	}
	slices.Sort(ecos)

	for _, name := range ecos {
		ds := repo.Datasets[name]
		sortedDS := *ds
		sortedDS.Packages = slices.Clone(ds.Packages)
		slices.SortFunc(sortedDS.Packages, func(a, b taxonomy.PackageRecord) int {
			return strings.Compare(a.PackageKey, b.PackageKey)
		})
		dsBytes, err := marshalPretty(sortedDS)
		if err != nil {
			return err
		}
		artifacts[fmt.Sprintf("dataset-%s-%s.json", name, ver)] = dsBytes
	}

	// Emit Shelfmark catalogctl v1 seed for Maven (the v1 channel ecosystem).
	if mavenDS, ok := repo.Datasets["maven"]; ok {
		seed, err := catalogv1.ExportSeed(repo.Taxonomy, mavenDS, v1Mode)
		if err != nil {
			return err
		}
		seedBytes, err := marshalPretty(seed)
		if err != nil {
			return err
		}
		artifacts[fmt.Sprintf("catalogctl-seed-v1-maven-%s.json", string(v1Mode))] = seedBytes
	}

	promptBytes := []byte(eval.RenderClassifierPrompt(repo.Taxonomy))
	artifacts[fmt.Sprintf("classifier-prompt-%s.txt", ver)] = promptBytes

	names := make([]string, 0, len(artifacts))
	for name := range artifacts {
		names = append(names, name)
	}
	slices.Sort(names)

	var sums strings.Builder
	for _, name := range names {
		data := artifacts[name]
		if err := os.WriteFile(filepath.Join(outDir, name), data, 0644); err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		fmt.Fprintf(&sums, "%s  %s\n", hex.EncodeToString(sum[:]), name)
		fmt.Fprintf(out, "wrote %s (%d bytes)\n", filepath.Join(outDir, name), len(data))
	}

	sumPath := filepath.Join(outDir, "SHA256SUMS")
	if err := os.WriteFile(sumPath, []byte(sums.String()), 0644); err != nil {
		return err
	}
	fmt.Fprintf(out, "wrote %s\n", sumPath)
	return nil
}

func cmdStats(repo *taxonomy.Repository, eco string, out io.Writer) error {
	ds, ok := repo.Datasets[eco]
	if !ok {
		return fmt.Errorf("unknown ecosystem %q", eco)
	}
	caps := repo.Taxonomy.AllCapabilities()
	roleCounts := map[string]int{}
	capCounts := map[string]int{}
	domainCounts := map[string]int{}
	products := map[string]bool{}
	for _, p := range ds.Packages {
		roleCounts[p.Role]++
		if p.Product != "" {
			products[p.Product] = true
		}
		for _, c := range p.Capabilities {
			capCounts[c]++
			if dom, _, ok := strings.Cut(c, "."); ok {
				domainCounts[dom]++
			}
		}
	}

	fmt.Fprintf(out, "purlcap v%s (%s dataset)\n", repo.Taxonomy.TaxonomyVersion, eco)
	fmt.Fprintf(out, "Domains: %d | Capabilities: %d | Roles: %d | Products: %d | Packages: %d\n\n",
		len(repo.Taxonomy.Domains), len(caps), len(repo.Taxonomy.Roles), len(products), len(ds.Packages))

	fmt.Fprintln(out, "By role:")
	for _, r := range repo.Taxonomy.Roles {
		fmt.Fprintf(out, "  %-16s %3d\n", r.ID, roleCounts[r.ID])
	}

	fmt.Fprintln(out, "\nBy domain:")
	for _, d := range repo.Taxonomy.Domains {
		fmt.Fprintf(out, "  %-16s %3d packages across %d capabilities\n", d.Domain, domainCounts[d.Domain], len(d.Capabilities))
	}

	// Count review_candidate and caution pairs within the golden dataset.
	candidates, cautions, nonRed := 0, 0, 0
	for i := 0; i < len(ds.Packages); i++ {
		for j := i + 1; j < len(ds.Packages); j++ {
			a := repo.Taxonomy.AssessOverlap(ds.Packages[i], ds.Packages[j])
			switch a.Verdict {
			case taxonomy.VerdictReviewCandidate:
				candidates++
			case taxonomy.VerdictCaution:
				cautions++
			case taxonomy.VerdictNonRedundant:
				nonRed++
			}
		}
	}
	fmt.Fprintf(out, "\nPairwise overlap profile across dataset:\n")
	fmt.Fprintf(out, "  review_candidate: %d pairs\n", candidates)
	fmt.Fprintf(out, "  caution:          %d pairs\n", cautions)
	fmt.Fprintf(out, "  non_redundant (shared capability suppressed by role/trait/relation): %d pairs\n", nonRed)
	return nil
}

func cmdAssess(repo *taxonomy.Repository, eco, keyA, keyB string, asJSON bool, out io.Writer) error {
	ds, ok := repo.Datasets[eco]
	if !ok {
		return fmt.Errorf("unknown ecosystem %q", eco)
	}
	idx := ds.Index()
	pkgA, okA := idx[keyA]
	if !okA {
		return fmt.Errorf("package %q not found in %s dataset", keyA, eco)
	}
	pkgB, okB := idx[keyB]
	if !okB {
		return fmt.Errorf("package %q not found in %s dataset", keyB, eco)
	}
	res := repo.Taxonomy.AssessOverlap(pkgA, pkgB)
	if asJSON {
		data, err := marshalPretty(res)
		if err != nil {
			return err
		}
		_, err = out.Write(data)
		return err
	}
	fmt.Fprintf(out, "%s vs %s\n", res.PackageA, res.PackageB)
	fmt.Fprintf(out, "  Verdict:     %s (%s)\n", res.Verdict, res.ReasonCode)
	fmt.Fprintf(out, "  Shared caps: %s\n", strings.Join(res.SharedCapabilities, ", "))
	fmt.Fprintf(out, "  Explanation: %s\n", res.Explanation)
	return nil
}

func cmdEval(repo *taxonomy.Repository, eco, predPath string, asJSON bool, out io.Writer) error {
	ds, ok := repo.Datasets[eco]
	if !ok {
		return fmt.Errorf("unknown ecosystem %q", eco)
	}
	raw, err := os.ReadFile(predPath)
	if err != nil {
		return err
	}
	var pf eval.PredictionFile
	if err := taxonomy.DecodeStrict(raw, &pf); err != nil {
		return fmt.Errorf("decode predictions: %w", err)
	}
	rep := eval.Evaluate(repo.Taxonomy, ds, repo.OverlapCases[eco], pf)
	if asJSON {
		data, err := marshalPretty(rep)
		if err != nil {
			return err
		}
		_, err = out.Write(data)
		return err
	}
	fmt.Fprintf(out, "Classifier evaluation: %s\n", rep.Classifier)
	fmt.Fprintf(out, "  Packages:          %d total | %d evaluated | %d abstained | %d missing (coverage %.1f%%)\n",
		rep.TotalPackages, rep.EvaluatedPackages, rep.AbstainedPackages, rep.MissingPredictions, rep.CoverageRate*100)
	fmt.Fprintf(out, "  Exact cap match:   %d/%d (%.1f%%)\n", rep.ExactCapMatch, rep.TotalPackages, rep.ExactCapAccuracy*100)
	fmt.Fprintf(out, "  Micro P / R / F1:  %.3f / %.3f / %.3f\n", rep.MicroPrecision, rep.MicroRecall, rep.MicroF1)
	fmt.Fprintf(out, "  Macro F1:          %.3f\n", rep.MacroF1)
	if rep.RoleEvaluated > 0 {
		fmt.Fprintf(out, "  Role accuracy:     %d/%d (%.1f%%)\n", rep.RoleCorrect, rep.RoleEvaluated, rep.RoleAccuracy*100)
	}
	fmt.Fprintf(out, "  Unknown labels:    %d\n", rep.UnknownLabels)
	if rep.OverlapCasesTotal > 0 {
		fmt.Fprintf(out, "  False overlaps:    %d/%d negative overlap cases\n", rep.FalseOverlapCases, rep.OverlapCasesTotal)
	}
	if len(rep.Confusions) > 0 {
		fmt.Fprintf(out, "\nTop confusions (%d total):\n", len(rep.Confusions))
		limit := min(10, len(rep.Confusions))
		for _, c := range rep.Confusions[:limit] {
			fmt.Fprintf(out, "  - %s: expected=%v(%s) got=%v(%s)\n", c.PackageKey, c.Expected, c.ExpRole, c.Predicted, c.PredRole)
		}
	}
	return nil
}

func marshalPretty(v any) ([]byte, error) {
	var buf strings.Builder
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return []byte(buf.String()), nil
}
