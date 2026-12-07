# Landscape Assessment — Existing Software Taxonomies

Date: 2026-12-07

Before proposing a new capability vocabulary, we assessed existing open-source and formal classification systems to verify what already exists and where the gap actually lies.

> **Key conclusion:** Cross-ecosystem open-source taxonomies **do already exist** (notably [`ecosyste-ms/oss-taxonomy`](https://github.com/ecosyste-ms/oss-taxonomy)), so Shelfmark must not claim to be the first cross-ecosystem software taxonomy. At the same time, project-level discovery taxonomies do not solve **SBOM-level architectural comparability** on their own. `purlcap` adopts a **hybrid approach**: borrowing product-level grouping and cross-linking to `oss-taxonomy` while adding the minimal artifact-level semantics (4 universal roles + differentiating traits + relations) needed to avoid false redundancy alarms.

## Comparative overview

| System | Scope | Structure | Primary use case | Fit & gap for Shelfmark redundancy analysis |
| --- | --- | --- | --- | --- |
| **[ecosyste-ms/oss-taxonomy](https://github.com/ecosyste-ms/oss-taxonomy)** (Andrew Nesbitt) | Cross-ecosystem OSS projects | 6 facets (`domain`, `role`, `technology`, `audience`, `layer`, `function`), YAML compiled to JSON, CodeMeta integration | Project discovery, ecosystem analytics, repository metadata | **Strength:** clean project-level model matching how humans think about libraries. **Gap:** `role` is project-level (`framework`, `library`, `cli-tool`), so `slf4j-api`, `logback-classic`, and `log4j-to-slf4j` (3 separate OSS projects) all look like competing logging libraries, and `postgresql` vs `h2` look like competing database drivers. |
| **[PyPI Trove Classifiers](https://pypi.org/classifiers/)** | Python / PyPI only | Controlled hierarchical strings (`Topic :: ...`, `Framework :: ...`) | Package registry browsing & filtering | Single-ecosystem, author-self-assigned, mixes maturity/license/environment/topic without comparability rules. |
| **[Crates.io Categories](https://crates.io/categories)** | Rust / Cargo only | Flat-to-shallow curated `categories.toml` | Crate discovery | Single-ecosystem, broad discovery buckets. |
| **[MvnRepository Categories](https://mvnrepository.com/open-source)** | JVM / Maven | Curated flat functional tags (`JSON Libraries`, `Logging Frameworks`, `Core Utilities`) | Developer library search | Proprietary curation, flat (mixes `slf4j-api` with `logback`, `jackson-annotations` with `gson`), no formal schema. |
| **[ACM CCS (2012)](https://www.acm.org/publications/class-2012)** | Computer science literature | Deep polyhierarchy (SKOS/XML) | Academic paper indexing | Classifies research topics, not concrete software artifacts. |
| **[Software Ontology (SWO)](https://github.com/allysonlister/swo)** | Scientific software | Formal OWL/OBO ontology | Reproducibility & provenance | Heavy OWL ontology focused on scientific workflows rather than enterprise SBOMs. |
| **[W3C SKOS](https://www.w3.org/TR/skos-reference/)** | Domain-independent | RDF vocabulary (`Concept`, `broader`, `narrower`, `prefLabel`) | Interoperable vocabulary exchange | Representation format only; provides no software capabilities out of the box. |

## Concrete example: why hybrid beats both extremes

Consider a standard Spring Boot service SBOM containing:
- `org.slf4j:slf4j-api`, `ch.qos.logback:logback-classic`, `org.apache.logging.log4j:log4j-to-slf4j`
- `com.fasterxml.jackson.core:jackson-databind`, `jackson-core`, `jackson-annotations`, `jackson-datatype-jsr310`
- `org.postgresql:postgresql`, `com.h2database:h2`

| Approach | Result |
| --- | --- |
| **Pure `ecosyste-ms/oss-taxonomy`** | Flags `slf4j` + `logback` + `log4j2` as 3 competing logging libraries, and `postgresql` + `h2` as 2 competing DB libraries. |
| **Over-granular JVM role taxonomy (8+ roles)** | Accurate for Maven, but introduces Java-specific tiers (`starter`, `foundation`, `extension`) that blur in Python, npm, Go, and Rust and add unnecessary classification complexity for non-replaceable sub-modules. |
| **Hybrid (`purlcap` v0.1)** | Groups sub-modules by `product` (`jackson`), separates only **4 universal roles** (`implementation`, `api`, `bridge`, `supporting`), checks differentiating traits (`target_database`), and links capabilities to `oss_taxonomy_refs` (`function:logging`, `function:serialization`, etc.). Works identically across Maven, PyPI, npm, Go, and Rust. |
