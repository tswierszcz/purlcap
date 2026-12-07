<p align="left">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/logo-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="assets/logo-light.svg">
    <img alt="purlcap — Capability Taxonomy for PURLs" src="assets/logo-light.svg" width="360">
  </picture>
</p>

# purlcap (v0.1)

A lightweight, cross-ecosystem **hybrid capability & substitutability taxonomy** for architectural redundancy analysis over software dependency inventories (SBOMs / PURLs), paired with a manually assessed Maven reference dataset and zero-dependency Go tooling.

> **Status: `v0.1.0-draft` (working specification & reference dataset).**
> Built as an operational specification and classifier evaluation baseline for [Shelfmark](../shelfmark). It does **not** claim formal standard status; practical value is earned through empirical accuracy and adoption.

## Design philosophy: the hybrid model

General project-level taxonomies (such as [`ecosyste-ms/oss-taxonomy`](https://github.com/ecosyste-ms/oss-taxonomy)) are great for describing *what an open-source project is*, and they reflect an important practical truth: **teams do not swap isolated sub-modules of a library** (nobody replaces `jackson-annotations` or `logback-core` on its own — you standardize on Jackson vs Gson, or Logback vs Log4j2).

However, SBOMs and Dependency-Track emit **artifact-level PURLs**, where pure project-level tags still create false alarms across *different* projects that cooperate (`slf4j-api` + `logback-classic` + `log4j-to-slf4j`; `javax.cache:cache-api` + `ehcache` + `hibernate-jcache`; `postgresql` + `h2`).

`purlcap` combines the simplicity of product-level grouping with the minimal artifact-level semantics needed for accurate SBOM overlap detection across **any ecosystem** (Maven, PyPI, npm, Go, Cargo, NuGet):

| Dimension | Purpose | Example |
| --- | --- | --- |
| **Capability** (`taxonomy/capabilities/*.json`) | Hierarchical, ecosystem-agnostic function (`<domain>.<capability>`), with optional `oss_taxonomy_refs` cross-links. | `caching.in-process`, `serialization.json`, `persistence.db-driver` |
| **Component role** (`taxonomy/roles.json`) | Just **4 universal roles** capturing substitutability across languages. | `implementation`, `api`, `bridge`, `supporting` |
| **Product** (`product`) | Groups multi-artifact modules belonging to one library family so sibling JARs/packages never collide. | `jackson`, `logback`, `spring-framework`, `opentelemetry`, `junit` |
| **Traits & Relations** (`traits`, `relations`) | Target compatibility qualifiers and explicit structural edges (`implements`, `extends`, `bridges`, `supersedes`). | `{"target_database": "postgresql"}`, `supersedes` |

**Core principle:** *Shared capability alone never implies substitutability or redundancy.*

## Why only 4 roles?

Instead of maintaining ecosystem-specific roles (`starter`, `foundation`, `extension`, `asset`, `tooling`), v0.1 uses 4 ecosystem-neutral roles that directly answer the architectural question *"is this an independent replaceable choice?"*:

1. **`implementation`** — Concrete runtime library/engine that a team actually chooses and can standardize (`caffeine`, `ehcache`, `jackson-databind`, `gson`, `logback-classic`, `liquibase-core`, `flyway-core`, `okhttp`).
2. **`api`** — Specification, facade, interface, or type/annotation contract without a concrete runtime engine (`slf4j-api`, `javax.cache:cache-api`, `opentelemetry-api`, `jakarta.validation-api`).
3. **`bridge`** — Compatibility shim, routing adapter, or framework glue connecting two distinct libraries/APIs (`log4j-to-slf4j`, `jcl-over-slf4j`, `hibernate-jcache`, `spring-data-jpa`, `spring-kafka`).
4. **`supporting`** — Non-substitutable sub-module, extension plugin, low-level kernel, starter/meta-package, static asset, or dev/build tooling that accompanies a product rather than competing on its own (`jackson-core`, `jackson-datatype-jsr310`, `spring-boot-starter-*`, `spring-boot-devtools`, WebJars).

Fewer, sharper roles work identically in Java, Python, JavaScript/TypeScript, Go, and Rust — and make automated LLM classification substantially more accurate.

## Repository layout

```text
purlcap/
├── spec/
│   ├── semantics.md                    # Normative v0.1 rules, hybrid comparability logic, versioning
│   ├── landscape.md                    # Honest comparison with ecosyste-ms/oss-taxonomy, Trove, CCS, SKOS
│   ├── shelfmark-integration.md        # Shelfmark integration guide (v1 seed, Go embed API, SchemaVersion 2)
│   └── schema/                         # JSON Schema (2020-12) for roles, capabilities, datasets, cases
├── taxonomy/
│   ├── roles.json                      # 4 universal component roles
│   └── capabilities/                   # 14 domain files (51 capabilities) + oss_taxonomy_refs
├── datasets/
│   ├── maven/
│   │   ├── packages.json               # 148 manually assessed Maven packages (golden set)
│   │   └── overlap_cases.json          # 30 pairwise architectural overlap regression cases
│   └── pypi/
│       ├── packages.json               # 29 Python (PyPI) packages proving cross-ecosystem fit
│       └── overlap_cases.json          # 14 Python pairwise overlap regression cases
├── pkg/
│   ├── taxonomy/                       # Strict loader, validator, and hybrid overlap assessor
│   ├── catalogv1/                      # Deterministic exporter to Shelfmark catalogctl import (v1)
│   └── eval/                           # Classifier evaluation harness (P/R/F1, role accuracy, false overlaps)
├── cmd/
│   └── purlcap/                    # Zero-dependency Go CLI: validate, build, assess, eval, stats, prompt
└── dist/                               # Deterministic compiled bundles + Shelfmark v1 seed + SHA256SUMS
```

## Quick start (Go 1.27, zero external dependencies)

```sh
# Validate taxonomy, datasets, overlap cases, and Shelfmark v1 export rules
go run ./cmd/purlcap validate

# Run full Go test suite with race detector
go test -race -count=1 ./...

# Print dataset, role, domain, and pairwise suppression statistics
go run ./cmd/purlcap stats

# Assess architectural comparability between two packages
go run ./cmd/purlcap assess maven:com.github.ben-manes.caffeine:caffeine maven:org.ehcache:ehcache
go run ./cmd/purlcap assess maven:org.slf4j:slf4j-api maven:ch.qos.logback:logback-classic
go run ./cmd/purlcap assess maven:org.postgresql:postgresql maven:com.h2database:h2

# Build deterministic dist/ artifacts (bundle, Shelfmark catalogctl v1 seed, prompt, SHA256SUMS)
go run ./cmd/purlcap build

# Evaluate classifier predictions against the golden dataset
go run ./cmd/purlcap eval -predictions path/to/predictions.json
```

See [spec/semantics.md](spec/semantics.md), [spec/landscape.md](spec/landscape.md), and [spec/shelfmark-integration.md](spec/shelfmark-integration.md) for full details.
