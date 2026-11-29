package cli

import (
	"github.com/openovax/syskit/internal/export"
)

// The CSV columns come from package export, which the desktop's export
// shares: a script that reads `syskit process list --csv` reads the same
// headers as a file saved from the window.

var processColumns = export.Processes().Columns
var portColumns = export.Ports().Columns
var connectionColumns = export.Connections().Columns
var fileColumns = export.Files().Columns
var handleColumns = export.Handles().Columns
