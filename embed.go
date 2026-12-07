// Package purlcap embeds the versioned capability and role taxonomy so Go
// consumers (such as Shelfmark running in a distroless container) can load the
// taxonomy and run overlap assessments without external data files on disk.
package purlcap

import (
	"embed"

	"github.com/tswierszcz/purlcap/pkg/taxonomy"
)

//go:embed taxonomy/roles.json taxonomy/capabilities/*.json
var embeddedTaxonomy embed.FS

// LoadTaxonomy returns a validated in-memory Taxonomy loaded from the embedded
// v0.1 specification files.
func LoadTaxonomy() (*taxonomy.Taxonomy, error) {
	return taxonomy.LoadTaxonomyFS(embeddedTaxonomy, "taxonomy")
}
