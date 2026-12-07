# purlcap — Semantics & Specification (v0.1)

Version: `0.1.0`
Status: Draft working specification (Hybrid cross-ecosystem model)

## 1. Design goals

1. **Cross-ecosystem simplicity.** Avoid language-specific role proliferation (such as Java-only `starter` or `foundation` tiers). The same 4 component roles and `product` grouping work across Maven, PyPI, npm, Go, Cargo, and NuGet.
2. **Model substitutable choices, not sub-modules.** Organizations replace whole libraries or engines (`jackson` ↔ `gson`, `caffeine` ↔ `ehcache`, `liquibase` ↔ `flyway`), not isolated sub-modules (`jackson-annotations`, `jackson-datatype-jsr310`). Sibling modules of the same `product` and `supporting` artifacts do not generate false overlap findings.
3. **Never equate capability with substitutability.** A `review_candidate` verdict means *"plausible architectural overlap worth reviewing"*, never *"safe to remove or swap without code/runtime verification"*.
4. **Interoperate with existing OSS vocabularies.** Capabilities carry optional `oss_taxonomy_refs` cross-references to [`ecosyste-ms/oss-taxonomy`](https://github.com/ecosyste-ms/oss-taxonomy) faceted tags (`function:*`, `domain:*`) without inheriting project-level ambiguity.
5. **Deterministic projection to Shelfmark `catalogprotocol` v1.** Rich v0.1 metadata compiles deterministically to valid v1 `catalogctl import` seeds.

## 2. Identifiers and core dimensions

- **Taxonomy version**: SemVer (`0.1.0`).
- **Domain ID**: `^[a-z][a-z0-9-]{1,31}$` (e.g. `caching`, `serialization`, `persistence`).
- **Capability ID**: `^<domain>\.[a-z][a-z0-9-]{1,47}$` (two-level hierarchy, e.g. `caching.in-process`, `serialization.json`).
- **Component role** (`taxonomy/roles.json` — 4 universal roles):
  - `implementation` — Concrete runtime library or engine representing an independent architectural choice.
  - `api` — Specification, facade, interface, or annotation/type contract without a runtime implementation.
  - `bridge` — Compatibility adapter, routing shim, or framework integration glue connecting two distinct libraries or APIs.
  - `supporting` — Non-substitutable sub-module, extension plugin, low-level kernel, starter/meta-package, static asset, or dev/build tooling accompanying a product or framework.
- **Product** (`product`, `^[a-z0-9][a-z0-9-]{1,47}$`): Canonical upstream library/product family identifier (e.g. `jackson`, `logback`, `log4j2`, `slf4j`, `caffeine`, `ehcache`, `spring-framework`, `spring-boot`, `httpcomponents`, `junit`). Groups multi-artifact packages so parts of one product do not falsely compete with each other.
- **Package key**: Canonical version-independent PURL coordinate `<ecosystem>:<namespace>:<name>` (e.g. `maven:com.google.guava:guava`, `npm:@scope:pkg` or `npm::axios`, `pypi::requests`, `golang:github.com/gin-gonic:gin`, `cargo::serde`).

## 3. Relations and traits

### Relations (`relations`)
| Relation type | Meaning | Example |
| --- | --- | --- |
| `implements` | Package implements contract `target`. | `logback-classic` → `slf4j-api` |
| `extends` | Package extends parent `target` with optional features/datatypes. | `jackson-datatype-jsr310` → `jackson-databind` |
| `bridges` | Package adapts or routes between `target` and another API/framework. | `log4j-to-slf4j` → `slf4j-api` |
| `builds_on` | Higher-level library layered atop lower-level `target`. | `jackson-databind` → `jackson-core` |
| `bundles` | Meta-package / starter pulls in `target`. | `spring-boot-starter-web` → `spring-webmvc` |
| `supersedes` | Newer major generation replacing legacy `target` (signals migration/upgrade review). | `httpclient5` → `httpclient`, `spring-boot-starter-webmvc` → `spring-boot-starter-web` |

### Differentiating traits (`traits`)
Key-value qualifiers capturing target-system or protocol boundaries that prevent false redundancy:
- `target_database`: `postgresql`, `mysql`, `h2`, `mariadb`, `mssql`, `oracle`
- `target_broker`: `kafka`, `amqp`
- `target_datastore`: `redis`
- `target_backend`: `prometheus`, `otlp`
- `xml_subfunction`, `wire_format`, `io_abstraction`, `protocol`, `expression_paradigm`
- `generation`: `legacy`, `current`

## 4. Overlap & comparability semantics

Given two distinct packages `A` and `B` sharing at least one capability `C`, `pkg/taxonomy.AssessOverlap` returns one of four deterministic verdicts:

1. **`no_shared_capability`** — `A` and `B` share no capability.
2. **`non_redundant`** — Structurally complementary, part of the same product, or targeting incompatible external systems:
   - Direct cooperating relation (`implements`, `extends`, `bridges`, `builds_on`, `bundles`) between `A` and `B`.
   - Same `product` with **no** `supersedes` relation between them (sibling modules of one product, e.g. `jackson-core` + `jackson-databind`, `spring-core` + `spring-beans`, `jackson-datatype-jsr310` + `jackson-datatype-hibernate6`).
   - Different component roles (`api` vs `implementation`, `bridge` vs `implementation`, `supporting` vs `implementation`).
   - Both packages have role `bridge` or `supporting` (with no `supersedes` relation between them).
   - Both packages declare a trait listed in `C.comparability.differentiating_traits` with different values (e.g. `target_database: postgresql` vs `h2`).
3. **`caution`** — Shared capability requiring extra architectural context before treating as a consolidation target:
   - Two `supporting` packages where one `supersedes` the other (e.g. `spring-boot-starter-webmvc` superseding `spring-boot-starter-web` across Boot 4 vs Boot 3: framework upgrade alignment, not two web engines).
   - Capability has `comparability.caution_only: true` (e.g. `utility.general`: `guava` vs `commons-lang3`).
   - Both packages have a role in `C.comparability.caution_roles` (e.g. two `api` facades like `slf4j-api` vs `commons-logging`).
4. **`review_candidate`** — Two distinct packages sharing capability `C` with matching comparable role (normally `implementation`), compatible differentiating traits, and no cooperating relation:
   - If one package `supersedes` the other (e.g. `httpclient5` vs `httpclient`, `commons-collections4` vs `commons-collections`), `reason_code` is `generation_migration_candidate`.
   - Otherwise `reason_code` is `comparable_implementations`.

## 5. Evidence, provenance, and classifier evaluation

- Every `reviewed` record MUST cite at least one public `https://` URL (no query parameters) and a concise summary.
- Automated classifiers MUST be measured against `datasets/<ecosystem>/packages.json` using `purlcap eval`, reporting Precision, Recall, F1, role accuracy, abstention/coverage rate, and false-overlap rate.

## 6. Projection to Shelfmark `catalogprotocol` v1

- **`conservative` (default):** comparable `implementation` packages (split by differentiating traits) and caution `api` facades receive stable `public:*` keys; `bridge` and `supporting` packages emit reviewed empty `category_keys: []` with rationale so flat v1 overlap detection never raises false positives.
- **`role-split`:** emits `public:<cap>` (for `implementation`) and `public:<cap>-<role>` for other roles.
- **`capability`:** emits pure `public:<domain>-<capability>` keys for future role-aware Shelfmark v2.
