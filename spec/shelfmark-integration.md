# Integrating `purlcap` into Shelfmark

Version: `0.1.0`
Target consumer: `github.com/tswierszcz/shelfmark`

This document specifies how Shelfmark can adopt `purlcap` incrementally across two stages:
- **Stage 1 (immediate, zero Shelfmark code changes):** use `dist/catalogctl-seed-v1-maven-conservative.json` with Shelfmark's existing `catalogprotocol` v1 (`SchemaVersion = 1`).
- **Stage 2 (native Go integration & `SchemaVersion = 2`):** import `github.com/tswierszcz/purlcap@v0.1.0` in `backend/go.mod`, upgrade the LLM classifier + `deps.dev` client, and persist `role`, `product`, `traits`, and `relations` so Shelfmark's redundancy findings and dashboard use `taxonomy.AssessOverlap` directly.

---

## Stage 1 — Immediate adoption on `catalogprotocol` v1

`purlcap build` compiles a deterministic v1 seed:
- `dist/catalogctl-seed-v1-maven-conservative.json`

How conservative projection works on flat v1:
- Comparable `implementation` packages receive stable `public:*` keys (with differentiating traits baked into the key, e.g. `public:persistence-db-driver-postgresql` vs `public:persistence-db-driver-h2`, so distinct DB drivers do not collide).
- Comparable/caution `api` facades receive `public:<cap>-api` keys (so `slf4j-api` never collides with `logback-classic`).
- Cooperating `bridge` and `supporting` packages emit reviewed empty `category_keys: []` with explicit rationale in `evidence`, preventing false overlap findings on flat v1.

Operator flow in Shelfmark's `catalog-server`:
```sh
catalogctl import -file /path/to/purlcap/dist/catalogctl-seed-v1-maven-conservative.json -by <operator>
catalogctl proposals
# Explicitly review desired packages (never auto-approve unreviewed proposals), then publish:
catalogctl review -package <key> -generation <gen> -by <reviewer> -reason '...' -at <RFC3339>
catalogctl publish -release-id maven-purlcap-0.1.0 -key-id <key-id> -key-file <private.pem> -at <RFC3339>
```

---

## Stage 2 — Native Go integration in `shelfmark/backend`

`github.com/tswierszcz/purlcap` has **zero external dependencies** (Go stdlib only) and embeds its v0.1 taxonomy via `//go:embed`, so it works cleanly inside Shelfmark's distroless Fly.io container with no extra runtime files:

```sh
cd /opt/src/shelfmark/backend
go get github.com/tswierszcz/purlcap@v0.1.0
```

```go
import (
    "github.com/tswierszcz/purlcap"
    "github.com/tswierszcz/purlcap/pkg/eval"
    "github.com/tswierszcz/purlcap/pkg/taxonomy"
)

tax, err := purlcap.LoadTaxonomy() // offline, embedded, validated
```

We recommend splitting Stage 2 into three small, independent changes in Shelfmark:

---

### Change 2A — Fix `deps.dev` repo lookup + upgrade LLM classifier prompt

**Current gaps in Shelfmark:**
1. `backend/internal/catalog/depsdev.go` decodes `links` as an object (`{"links": {"repo": "..."}}`), whereas `api.deps.dev/v3/systems/maven/packages/{pkg}/versions/{ver}` returns `links` as an **array** (`[{"label": "SOURCE_REPO", "url": "..."}]`). Because decode errors return `found=false`, `DepsDevClient` silently misses and falls back to an extra LLM `FindRepo` call for every library.
2. `backend/internal/catalog/openrouter.go` sends only PURL, GitHub `topics`, and a bare list of 14 category names — no category definitions, no `includes`/`excludes` boundaries, no GitHub repo `description`, and treats any non-empty JSON array as `confident=true`.

**Recommended updates:**
1. Fix `depsDevResponse` in `depsdev.go` to decode `Links []struct { Label string; URL string }` and select `SOURCE_REPO` (falling back to `HOMEPAGE` if it points to `github.com`).
2. Extend `GitHubClient` (`github.go`) to also return `description` alongside `topics` (same `/repos/{owner}/{name}` response, zero extra HTTP requests).
3. Upgrade `OpenRouterClient.Categorize` to:
   - Embed structured definitions (`eval.RenderClassifierPrompt(tax)` or capability definitions + `includes`/`excludes` for the active taxonomy),
   - Request structured JSON output:
     ```json
     {
       "capabilities": ["caching.in-process"],
       "role": "implementation",
       "product": "caffeine",
       "traits": {},
       "abstained": false,
       "rationale": "Short factual justification"
     }
     ```
   - Treat `abstained: true` or empty `capabilities` (when not intentionally reviewed-empty) as `needs_manual` (`confident=false`), rather than equating any non-empty output with confidence.
4. Measure classifier accuracy before and after using `purlcap eval -predictions <dump.json>` against `datasets/maven/packages.json` (148 manually assessed packages + 30 overlap regression cases).

---

### Change 2B — `catalogprotocol` SchemaVersion 2 + additive SQL schema + `AssessOverlap`

#### 1. Wire contract (`SchemaVersion = 2`)

Keep `SchemaVersion = 1` supported for existing snapshots; add `SchemaVersion = 2` for role-aware signed bundles:

- `manifest.json`:
  - `schema_version`: `2`
  - `min_client_schema`: `2`
  - `channel`: `"maven-reviewed"` (future: `"pypi-reviewed"`, etc.)
  - `files`: exact allowlist of `taxonomy.json` and `classifications.json` (same Ed25519 envelope & SHA-256 verification rules).
- `taxonomy.json` (v2):
  - Full `taxonomy.Taxonomy` object (`schema_version`, `taxonomy_version`, `roles`, `domains` with capability `id`, `name`, `definition`, `includes`, `excludes`, `comparability`, `v1_key`, `oss_taxonomy_refs`).
- `classifications.json` (v2):
  - Extends each v1 `Classification` record with four optional-for-v1 / required-for-v2 fields:
    ```json
    {
      "package_key": "maven:org.postgresql:postgresql",
      "revision_id": "rev-...",
      "state": "reviewed",
      "category_keys": ["persistence.db-driver"],
      "role": "implementation",
      "product": "postgresql-jdbc",
      "traits": {"target_database": "postgresql"},
      "relations": [],
      "evidence": [{"url": "https://jdbc.postgresql.org/", "summary": "..."}],
      "reviewed_by": "...",
      "reviewed_at": "2026-12-07T00:00:00Z",
      "reason": "..."
    }
    ```

#### 2. Additive SQL migration in Shelfmark (expand-only)

Add a new numbered migration pair (e.g. `0019_purlcap_metadata.{up,down}.sql`) on `classification_revisions` (never modifying applied migrations):
- `component_role text NULL CHECK (component_role IN ('implementation', 'api', 'bridge', 'supporting'))`
- `product text NULL`
- `traits jsonb NOT NULL DEFAULT '{}'::jsonb`
- `relations jsonb NOT NULL DEFAULT '[]'::jsonb`

Expose these columns through `effective_library_classifications` (and project `component_role` / `product` onto read queries without breaking existing v1 queries).

**Backward-compatibility rule for legacy/unannotated rows:**
- If a library's effective revision has `component_role IS NULL` (legacy M-1/v1 row), treat it conservatively as unverified (`role = "implementation"` for compatibility with existing reports, surfaced with a clear `"legacy_untyped"` indicator until re-classified or covered by a v2 snapshot).

#### 3. Overlap detection in `finding_review.go` and `dashboard.go`

Currently, `findingsTx` (`finding_review.go`) and `DashboardStats` (`dashboard.go`) flag any category containing `>= 2` distinct confirmed direct `package_id`s.

With `purlcap`:
1. Build a `taxonomy.PackageRecord` for each confirmed direct package in a category group (populating `PackageKey`, `Product`, `Capabilities`, `Role`, `Traits`, `Relations`).
2. Evaluate pairs using `tax.AssessOverlap(a, b)`:
   - Suppress pairs where every pair in the group evaluates to `non_redundant` (e.g. `postgresql` + `h2`, `slf4j-api` + `logback-classic`, `jackson-databind` + `jackson-datatype-jsr310`, `jackson-datatype-jsr310` + `jackson-datatype-hibernate6`).
   - Surface findings with their strongest pairwise verdict (`review_candidate` or `caution`) and `reason_code` (`comparable_implementations`, `generation_migration_candidate`, `caution_only_capability`, `caution_role_overlap`, `supporting_generation_migration`).
3. Include `role`, `product`, `traits`, and `verdict`/`reason_code` inside `FindingMember` / `FindingContext` so the existing SHA-256 fingerprint automatically triggers `NeedsReview` whenever a package's role, product, or traits change!

---

### Change 2C — UI surfacing in Shelfmark (`web/`)

- **Redundancy report (`/redundancy`) & Finding reviews:**
  - Show a compact `Badge` for `role` (`implementation`, `api`, `bridge`, `supporting`) and `product` alongside each library.
  - Distinguish `review_candidate` from `caution` findings and display `explanation` / `reason_code` (e.g., *"Broad utility capability — verify call sites"* or *"Generation migration candidate"*).
- **Dashboard (`/dashboard`):**
  - Count only categories with at least one `review_candidate` or `caution` pair as redundancy hotspots (eliminating false hotspots from JDBC drivers and cooperating framework modules).
- **Organization (`/organization`):**
  - Group or filter by `product` / canonical package rather than showing duplicate rows per version when picking strategic standards.

---

## Verification checklist for Shelfmark integration

1. **Regression against Shelfmark's 3 public study apps** (Petclinic, JHipster, Checkstyle):
   - `caffeine` vs `ehcache` → `review_candidate` (`comparable_implementations`)
   - `h2` vs `mysql-connector-j` vs `postgresql` → **0 findings** (`non_redundant` / `differentiating_trait_mismatch`)
   - `slf4j-api` vs `commons-logging` → `caution` (`caution_role_overlap`)
   - `slf4j-api` vs `logback-classic` / `slf4j-simple` → **0 findings** (`non_redundant`)
   - `guava` vs `commons-lang3` → `caution` (`caution_only_capability`)
   - `spring-boot-starter-web` vs `spring-boot-starter-webmvc` → `caution` (`supporting_generation_migration`)
   - `jackson-datatype-jsr310` vs `jackson-datatype-hibernate6` → **0 findings** (`non_redundant` / `same_product`)
2. **Classifier benchmark gate:** run `purlcap eval` on the upgraded OpenRouter classifier against `datasets/maven/packages.json` and record measured Precision, Recall, F1, role accuracy, and false-overlap count in Shelfmark's change report.
