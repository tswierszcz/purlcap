// Package eval scores automated classifier predictions against a manually
// assessed reference dataset and generates structured taxonomy prompt context.
package eval

import (
	"fmt"
	"slices"
	"strings"

	"github.com/tswierszcz/purlcap/pkg/taxonomy"
)

// PredictionFile is the JSON format accepted by `purlcap eval`.
type PredictionFile struct {
	Classifier  string       `json:"classifier"`
	GeneratedAt string       `json:"generated_at,omitempty"`
	Predictions []Prediction `json:"predictions"`
}

type Prediction struct {
	PackageKey   string   `json:"package_key"`
	Product      string   `json:"product,omitempty"`
	Capabilities []string `json:"capabilities"`
	Role         string   `json:"role,omitempty"`
	Abstained    bool     `json:"abstained,omitempty"`
}

type LabelMetrics struct {
	Label     string  `json:"label"`
	TP        int     `json:"tp"`
	FP        int     `json:"fp"`
	FN        int     `json:"fn"`
	Precision float64 `json:"precision"`
	Recall    float64 `json:"recall"`
	F1        float64 `json:"f1"`
}

type Confusion struct {
	PackageKey string   `json:"package_key"`
	Expected   []string `json:"expected_capabilities"`
	Predicted  []string `json:"predicted_capabilities"`
	ExpRole    string   `json:"expected_role"`
	PredRole   string   `json:"predicted_role,omitempty"`
}

type Report struct {
	Classifier         string         `json:"classifier"`
	TotalPackages      int            `json:"total_packages"`
	EvaluatedPackages  int            `json:"evaluated_packages"`
	MissingPredictions int            `json:"missing_predictions"`
	AbstainedPackages  int            `json:"abstained_packages"`
	CoverageRate       float64        `json:"coverage_rate"`
	ExactCapMatch      int            `json:"exact_capability_match"`
	ExactCapAccuracy   float64        `json:"exact_capability_accuracy"`
	RoleEvaluated      int            `json:"role_evaluated"`
	RoleCorrect        int            `json:"role_correct"`
	RoleAccuracy       float64        `json:"role_accuracy"`
	MicroPrecision     float64        `json:"micro_precision"`
	MicroRecall        float64        `json:"micro_recall"`
	MicroF1            float64        `json:"micro_f1"`
	MacroF1            float64        `json:"macro_f1"`
	UnknownLabels      int            `json:"unknown_labels"`
	FalseOverlapCases  int            `json:"false_overlap_cases"`
	OverlapCasesTotal  int            `json:"overlap_cases_total"`
	PerCapability      []LabelMetrics `json:"per_capability"`
	Confusions         []Confusion    `json:"confusions"`
}

// Evaluate compares classifier predictions against the golden dataset and
// optionally measures how predicted labels affect overlap cases (false alarms).
func Evaluate(tax *taxonomy.Taxonomy, ds *taxonomy.Dataset, cases *taxonomy.OverlapCasesFile, pf PredictionFile) Report {
	predByKey := make(map[string]Prediction, len(pf.Predictions))
	for _, p := range pf.Predictions {
		predByKey[p.PackageKey] = p
	}

	rep := Report{
		Classifier:    pf.Classifier,
		TotalPackages: len(ds.Packages),
		PerCapability: make([]LabelMetrics, 0),
		Confusions:    make([]Confusion, 0),
	}

	tpMap := map[string]int{}
	fpMap := map[string]int{}
	fnMap := map[string]int{}
	seenLabels := map[string]bool{}

	for _, gold := range ds.Packages {
		for _, c := range gold.Capabilities {
			seenLabels[c] = true
		}
		pred, ok := predByKey[gold.PackageKey]
		if !ok {
			rep.MissingPredictions++
			for _, c := range gold.Capabilities {
				fnMap[c]++
			}
			continue
		}
		if pred.Abstained || len(pred.Capabilities) == 0 {
			rep.AbstainedPackages++
			for _, c := range gold.Capabilities {
				fnMap[c]++
			}
			rep.Confusions = append(rep.Confusions, Confusion{
				PackageKey: gold.PackageKey,
				Expected:   gold.Capabilities,
				Predicted:  nonNil(pred.Capabilities),
				ExpRole:    gold.Role,
				PredRole:   pred.Role,
			})
			continue
		}

		rep.EvaluatedPackages++
		goldSet := toSet(gold.Capabilities)
		predSet := toSet(pred.Capabilities)

		for c := range predSet {
			seenLabels[c] = true
			if _, valid := tax.Capability(c); !valid {
				rep.UnknownLabels++
			}
			if goldSet[c] {
				tpMap[c]++
			} else {
				fpMap[c]++
			}
		}
		for c := range goldSet {
			if !predSet[c] {
				fnMap[c]++
			}
		}

		exactCap := setsEqual(goldSet, predSet)
		if exactCap {
			rep.ExactCapMatch++
		}
		roleOK := true
		if pred.Role != "" {
			rep.RoleEvaluated++
			if pred.Role == gold.Role {
				rep.RoleCorrect++
			} else {
				roleOK = false
			}
		}
		if !exactCap || !roleOK {
			rep.Confusions = append(rep.Confusions, Confusion{
				PackageKey: gold.PackageKey,
				Expected:   gold.Capabilities,
				Predicted:  nonNil(pred.Capabilities),
				ExpRole:    gold.Role,
				PredRole:   pred.Role,
			})
		}
	}

	var totalTP, totalFP, totalFN int
	var macroF1Sum float64
	labels := make([]string, 0, len(seenLabels))
	for l := range seenLabels {
		labels = append(labels, l)
	}
	slices.Sort(labels)

	for _, l := range labels {
		tp, fp, fn := tpMap[l], fpMap[l], fnMap[l]
		totalTP += tp
		totalFP += fp
		totalFN += fn
		p := safeDiv(tp, tp+fp)
		r := safeDiv(tp, tp+fn)
		f1 := f1Score(p, r)
		macroF1Sum += f1
		rep.PerCapability = append(rep.PerCapability, LabelMetrics{
			Label:     l,
			TP:        tp,
			FP:        fp,
			FN:        fn,
			Precision: p,
			Recall:    r,
			F1:        f1,
		})
	}

	if rep.TotalPackages > 0 {
		rep.CoverageRate = float64(rep.EvaluatedPackages) / float64(rep.TotalPackages)
		rep.ExactCapAccuracy = float64(rep.ExactCapMatch) / float64(rep.TotalPackages)
	}
	if rep.RoleEvaluated > 0 {
		rep.RoleAccuracy = float64(rep.RoleCorrect) / float64(rep.RoleEvaluated)
	}
	rep.MicroPrecision = safeDiv(totalTP, totalTP+totalFP)
	rep.MicroRecall = safeDiv(totalTP, totalTP+totalFN)
	rep.MicroF1 = f1Score(rep.MicroPrecision, rep.MicroRecall)
	if len(labels) > 0 {
		rep.MacroF1 = macroF1Sum / float64(len(labels))
	}

	// Check false-overlap impact on negative overlap cases using predicted labels.
	if cases != nil {
		goldIdx := ds.Index()
		for _, oc := range cases.Cases {
			if oc.ExpectedVerdict != taxonomy.VerdictNonRedundant && oc.ExpectedVerdict != taxonomy.VerdictNoSharedCapability {
				continue
			}
			rep.OverlapCasesTotal++
			pa, okA := predByKey[oc.PackageA]
			pb, okB := predByKey[oc.PackageB]
			if !okA || !okB || pa.Abstained || pb.Abstained {
				continue
			}
			recA := goldIdx[oc.PackageA]
			recB := goldIdx[oc.PackageB]
			recA.Capabilities = pa.Capabilities
			recB.Capabilities = pb.Capabilities
			if pa.Role != "" {
				recA.Role = pa.Role
			}
			if pb.Role != "" {
				recB.Role = pb.Role
			}
			if pa.Product != "" {
				recA.Product = pa.Product
			}
			if pb.Product != "" {
				recB.Product = pb.Product
			}
			// Clear gold relations when assessing raw classifier output so we see if role+product+capability alone prevents false alarms.
			recA.Relations = nil
			recB.Relations = nil
			verdict := tax.AssessOverlap(recA, recB).Verdict
			if verdict == taxonomy.VerdictReviewCandidate {
				rep.FalseOverlapCases++
			}
		}
	}

	slices.SortFunc(rep.Confusions, func(a, b Confusion) int {
		return strings.Compare(a.PackageKey, b.PackageKey)
	})

	return rep
}

// RenderClassifierPrompt builds a deterministic, compact prompt reference
// containing every role and capability definition with include/exclude rules
// so an LLM classifier has explicit decision boundaries.
func RenderClassifierPrompt(tax *taxonomy.Taxonomy) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# purlcap v%s — Classifier Reference\n\n", tax.TaxonomyVersion)
	b.WriteString("Classify each software package by assigning:\n")
	b.WriteString("1. `capabilities`: 1 or more capability IDs from the list below (or [] if uncertain/out of scope).\n")
	b.WriteString("2. `role`: exactly 1 of the 4 universal component roles (`implementation`, `api`, `bridge`, `supporting`).\n")
	b.WriteString("3. `product`: canonical lowercase upstream product/family slug (e.g. `jackson`, `logback`, `spring-boot`).\n")
	b.WriteString("4. `abstained`: true if evidence is insufficient to classify confidently.\n")
	b.WriteString("Never invent IDs outside these lists. Shared capability does NOT imply substitutability.\n\n")

	b.WriteString("## Component Roles\n\n")
	for _, r := range tax.Roles {
		fmt.Fprintf(&b, "- `%s` (%s): %s Examples: %s.\n", r.ID, r.Name, r.Definition, strings.Join(r.Examples, ", "))
	}

	b.WriteString("\n## Capabilities\n\n")
	for _, d := range tax.Domains {
		fmt.Fprintf(&b, "### %s (`%s`)\n", d.Name, d.Domain)
		for _, c := range d.Capabilities {
			fmt.Fprintf(&b, "- `%s` (%s): %s\n", c.ID, c.Name, c.Definition)
			fmt.Fprintf(&b, "  - Includes: %s\n", strings.Join(c.Includes, "; "))
			fmt.Fprintf(&b, "  - Excludes: %s\n", strings.Join(c.Excludes, "; "))
			if len(c.Comparability.DifferentiatingTraits) > 0 {
				fmt.Fprintf(&b, "  - Differentiating traits: %s\n", strings.Join(c.Comparability.DifferentiatingTraits, ", "))
			}
			if len(c.OSSTaxonomyRefs) > 0 {
				fmt.Fprintf(&b, "  - OSS Taxonomy refs: %s\n", strings.Join(c.OSSTaxonomyRefs, ", "))
			}
		}
		b.WriteString("\n")
	}
	return b.String()
}

func toSet(items []string) map[string]bool {
	s := make(map[string]bool, len(items))
	for _, item := range items {
		s[item] = true
	}
	return s
}

func setsEqual(a, b map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for k := range a {
		if !b[k] {
			return false
		}
	}
	return true
}

func nonNil(s []string) []string {
	if s == nil {
		return make([]string, 0)
	}
	return s
}

func safeDiv(num, den int) float64 {
	if den == 0 {
		return 0
	}
	return float64(num) / float64(den)
}

func f1Score(p, r float64) float64 {
	if p+r == 0 {
		return 0
	}
	return 2 * p * r / (p + r)
}
