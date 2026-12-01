package domain

// HostsLineKind is what one line of the hosts file is.
type HostsLineKind int

const (
	// HostsLineBlank is an empty line, kept for the layout it gives.
	HostsLineBlank HostsLineKind = iota
	// HostsLineComment is a comment that names no mapping.
	HostsLineComment
	// HostsLineEntry is an active "address names" mapping.
	HostsLineEntry
	// HostsLineDisabled is a mapping commented out, which the page can enable
	// again.
	HostsLineDisabled
	// HostsLineOther is a line the parser does not understand, kept exactly as
	// it was.
	HostsLineOther
)

// HostsEntry is one mapping of names to an address.
type HostsEntry struct {
	Address string
	Names   []string
	Comment string
	Enabled bool
}

// HostsLine is one line of the file, kept with the bytes it was so that a
// save writes back, byte for byte, the lines nobody edited.
type HostsLine struct {
	Kind  HostsLineKind
	Raw   string // the original line, without its line ending
	Entry HostsEntry
	// EOL is the line ending this line had, so a file with mixed endings
	// keeps them; it is empty for a last line that had none.
	EOL string
	// Dirty marks an entry the page edited: it is written from Entry rather
	// than from Raw.
	Dirty bool
}

// HostsFile is a parsed hosts file with what a save needs to be safe.
type HostsFile struct {
	Path   string
	Lines  []HostsLine
	EOL    string // the ending a new line gets: "\r\n" or "\n"
	BOM    bool
	Hash   string // sha256 of the bytes read; empty when the file is new
	Exists bool
}
