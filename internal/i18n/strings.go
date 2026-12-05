// Package i18n holds SysKit's interface text in the languages it is
// written in.
//
// The strings are fields of one struct per language rather than keys in a
// map: a missing translation is then a compile error, not a blank label
// nobody notices until a user reports it. Adding a language means adding a
// value of Strings and the compiler lists every field it still needs.
package i18n

import (
	"strings"
)

// Language is a language the interface can be shown in.
type Language string

const (
	// English is the source language: every other translation follows it.
	English Language = "en"
	// Chinese is Simplified Chinese, the interface's other language.
	Chinese Language = "zh-Hans"
)

// Languages are the choices a settings page offers, in the order it shows
// them.
var Languages = []Language{English, Chinese}

// Tag is the BCP 47 tag of the language, as MyGo's locale API takes it.
func (l Language) Tag() string { return string(l) }

// Name is the language's own name, which is how a language list reads to
// someone who cannot read the current one yet.
func (l Language) Name() string {
	switch l {
	case Chinese:
		return "中文"
	default:
		return "English"
	}
}

// FromTag maps a BCP 47 tag to the language to show: a Chinese tag of any
// region and script is Chinese, and anything else is English.
//
// Matching on the prefix is deliberate. MyGo reports tags such as
// "zh-Hans-CN"; demanding an exact match would leave Chinese users in
// English because their tag was longer than expected.
func FromTag(tag string) Language {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(tag)), "zh") {
		return Chinese
	}
	return English
}

// Strings is the whole interface text of one language.
//
// Groups keep it readable as it grows: the window chrome, each page, the
// table headers, the settings page, and the messages a collection reports.
type Strings struct {
	// App is the window's own words.
	App struct {
		Name     string
		Settings string
	}

	// Tray is the menu bar's menu. Its labels live outside the window, so
	// a language change has to rebuild it rather than redraw it.
	Tray struct {
		Open         string
		Settings     string
		CheckUpdates string
		Quit         string
	}

	// Page names, as the sidebar shows them.
	Pages struct {
		Overview  string
		Processes string
		Ports     string
		Network   string
		Files     string
		Hosts     string
		SSH       string
		Handles   string
		Settings  string
	}

	// Chrome is the toolbar and the status line every page shares.
	Chrome struct {
		Search           string
		SearchHint       string
		Refresh          string
		ExportCSV        string
		AutoRefresh      string
		AutoRefreshHint  string
		Columns          string
		ExpandAll        string
		CollapseAll      string
		ToggleSidebar    string
		Stop             string
		ForceStop        string
		Loading          string
		Copy             string
		Copied           string
		Live             string
		LiveHint         string
		View             string
		Tree             string
		List             string
		ExportFailed     string
		ExportCSVDialog  string
		SettingsNotSaved string
	}

	// Status is the state of a collection, as the header reports it.
	Status struct {
		Loading   string
		Failed    string
		Cancelled string
		NotLoaded string
		Partial   string
		Rows      string
		Of        string
	}

	// Overview is the summary page.
	Overview struct {
		Processes                string
		TCPPorts                 string
		UDPPorts                 string
		Connections              string
		TopMemory                string
		TopCPU                   string
		TopDisk                  string
		TopNetwork               string
		NoMemory                 string
		Hint                     string
		NothingRanked            string
		NetworkTitle             string
		NetworkRecv              string
		NetworkSend              string
		NetworkSinceBoot         string
		NetworkNotMeasured       string
		NetworkPerAppNotMeasured string
		NetworkPerAppFailed      string
	}

	// Tables are the column headers, by page.
	Tables struct {
		PID         string
		PPID        string
		Name        string
		CPU         string
		Memory      string
		DiskRead    string
		DiskWrite   string
		Connections string
		User        string
		Status      string
		Protocol    string
		Local       string
		Port        string
		Remote      string
		State       string
		Process     string
		FD          string
		Access      string
		Type        string
		ID          string
		Path        string
		Table       string
		Threads     string
		Started     string
		Executable  string
		Cmdline     string
		Actions     string
	}

	// Details is the inspector under a table.
	Details struct {
		Title     string
		Show      string
		Hide      string
		ParentPID string
		Kill      string
		KillHint  string
	}

	// Empty explains a page with no rows, in the order the reasons matter.
	Empty struct {
		NothingMatches       string
		NothingMatchesDetail string
		NotCollected         string
		NotCollectedHint     string
		Refused              string
		RefusedHint          string
		NothingToShow        string
		AskQuestion          string
		AskQuestionHint      string
		CouldNotAnswer       string
		CouldNotAnswerHint   string
		PartialNothing       string
		PartialNothingHint   string
	}

	// Files is the page that asks a question before it collects.
	Files struct {
		ByPath      string
		ByProcess   string
		Path        string
		PathHint    string
		PIDHint     string
		Find        string
		Browse      string
		BrowseTitle string
		ByHandle    string
	}

	// Release closes one file handle a process holds, which frees the file
	// without ending the process.
	Release struct {
		Button      string
		Hint        string
		Title       string
		Message     string
		Detail      string
		Confirm     string
		Succeeded   string
		Failed      string
		NotOwned    string
		Unsupported string
		Stale       string
		Self        string
	}

	// Hosts is the page that edits the system hosts file. Saving asks the
	// system for the privileges the write needs.
	Hosts struct {
		Path                  string
		Reload                string
		List                  string
		Raw                   string
		Add                   string
		Enabled               string
		Address               string
		Names                 string
		Comment               string
		Delete                string
		Discard               string
		Save                  string
		SaveHint              string
		NoChanges             string
		Unsaved               string
		Blocked               string
		Problems              string
		Warnings              string
		Saved                 string
		SaveFailed            string
		Unavailable           string
		ElevationCancelled    string
		ElevationUnavailable  string
		ChangedOutside        string
		LoadFailed            string
		BadAddress            string
		NoNames               string
		BadName               string
		NameTooLong           string
		Duplicate             string
		NameMultipleAddresses string
		DiscardTitle          string
		DiscardMessage        string
	}

	// SSH is the page that lists the user's ssh keys and generates
	// isolated ones for the services they use.
	SSH struct {
		Path                   string
		Reload                 string
		Generate               string
		Name                   string
		Managed                string
		Type                   string
		Fingerprint            string
		Permissions            string
		Agent                  string
		CopyPublic             string
		CommandTitle           string
		CommonCommands         string
		CommonHint             string
		CmdGenerate            string
		CmdInstall             string
		CmdLogin               string
		CmdLocal               string
		CmdRemote              string
		CmdDynamic             string
		CmdKeepAlive           string
		CmdEffective           string
		Empty                  string
		EmptyHint              string
		Unavailable            string
		LoadFailed             string
		GenerateTitle          string
		Purpose                string
		PurposeHint            string
		Algorithm              string
		Comment                string
		CommentHint            string
		Passphrase             string
		PassphraseHint         string
		Create                 string
		GeneratedTitle         string
		GeneratedHint          string
		NameInvalid            string
		NameExists             string
		AlgorithmRefused       string
		GenerateFailed         string
		Encrypted              string
		PermOwner              string
		PermOpen               string
		PermUnknown            string
		AgentHeld              string
		AgentNot               string
		AgentUnknown           string
		Keys                   string
		Hosts                  string
		Edit                   string
		EditTitle              string
		NewName                string
		NewNameHint            string
		OldPassphrase          string
		OldPassphraseHint      string
		NewPassphrase          string
		NewPassphraseHint      string
		NewPassphraseKeep      string
		RemovePassphrase       string
		PassphraseNeeded       string
		Optional               string
		Save                   string
		FixPermissions         string
		DeleteConfirm          string
		KeyInUse               string
		KeyReferenced          string
		KeyUsedByTunnel        string
		HostUsedByTunnel       string
		PassphraseWrong        string
		EditFailed             string
		Saved                  string
		Deleted                string
		ConfigPath             string
		Bind                   string
		Unbind                 string
		Bound                  string
		Unbound                string
		HostInvalid            string
		BindWildcard           string
		HostCol                string
		HostNameCol            string
		IdentityCol            string
		UserCol                string
		PortCol                string
		NoHosts                string
		NoHostsHint            string
		NewHost                string
		EditHost               string
		HostExists             string
		NoKey                  string
		DeleteHostTitle        string
		DeleteHostConfirm      string
		HostsManagedHint       string
		BindTitle              string
		BindIncludeNote        string
		BindFailed             string
		BindRemoteHint         string
		TunnelAuthHint         string
		TunnelAuthFailed       string
		TunnelHostKeyFailed    string
		UnbindConfirmTitle     string
		UnbindConfirm          string
		Passwordless           string
		Diagnose               string
		DiagnoseHint           string
		RemoteTitle            string
		DiagnoseTitle          string
		DiagnoseHostKeyUnknown string
		AlertTitle             string
		RemoteUser             string
		RemoteKey              string
		RemotePassword         string
		RemotePassphrase       string
		RemoteConnect          string
		RemoteRun              string
		RemoteFingerprint      string
		RemoteTrust            string
		RemoteChanged          string
		RemoteInstalled        string
		RemoteVerified         string
		RemoteVerifyFailed     string
		RemoteVerifyUnknown    string
		RemoteFailed           string
		RemoteNoKeys           string
		RemoteAuthMissing      string
		SelectedKey            string
		StepResolve            string
		StepConnect            string
		StepHandshake          string
		StepAuth               string
		Tunnels                string
		NewTunnel              string
		TunnelLog              string
		TunnelLogTitle         string
		NoLog                  string
		TunnelTest             string
		TunnelTestOK           string
		TunnelTestFailed       string
		TunnelTestRemoteHint   string
		TunnelTestNotRunning   string
		Kind                   string
		TunnelLocal            string
		TunnelRemote           string
		TunnelDynamic          string
		BindAddress            string
		Target                 string
		TunnelHost             string
		Start                  string
		Stop                   string
		Running                string
		Stopped                string
		LastLine               string
		NoTunnels              string
		NoTunnelsHint          string
		DeleteTunnelTitle      string
		DeleteTunnelConfirm    string
		ExposeTitle            string
		ExposeBody             string
		ExposeAccept           string
		TunnelFailed           string
		TunnelNameTaken        string
		TunnelRunning          string
		TunnelPortInUse        string
		EditTunnel             string
		TunnelStarted          string
		TunnelStopped          string
		TunnelExited           string
	}

	// Handles is the page that lists what a process holds.
	Handles struct {
		Load    string
		PIDHint string
	}

	// Ports is the page whose rows group into a tree.
	Ports struct {
		View              string
		ByApp             string
		ByProcess         string
		AllPorts          string
		Apps              string
		NoPorts           string
		CopyPort          string
		AllInterfaces     string
		Localhost         string
		UnknownOwner      string
		Port              string
		Ports             string
		NoPortsForProcess string
	}

	// Kill is the confirmation and its outcome, which must be explicit:
	// the action cannot be undone.
	Kill struct {
		Title           string
		Message         string
		Detail          string
		Confirm         string
		Force           string
		ForceDetail     string
		Cancel          string
		NotOwned        string
		Failed          string
		Succeeded       string
		NotRunning      string
		Unsupported     string
		GroupTitle      string
		GroupMessage    string
		GroupDetail     string
		ConfirmAll      string
		ConfirmAllShort string
		GroupEnded      string
		GroupRefused    string
		GroupFailed     string
	}

	// Settings is the preferences page.
	Settings struct {
		Title          string
		Appearance     string
		Theme          string
		ThemeSystem    string
		ThemeLight     string
		ThemeDark      string
		Language       string
		LanguageHint   string
		LanguageSystem string
		Data           string
		Refresh        string
		RefreshHint    string
		RefreshOff     string
		Seconds        string
		About          string
		Version        string
		Platform       string
		Build          string
		ConfigPath     string
		Updates        string
		UpdatesHint    string
		CheckUpdates   string
		SaveFailed     string
		UnknownTab     string
	}

	// Common is what several places say.
	// ProcessState is how a process is running, as the platform reports it.
	ProcessState struct {
		Running   string
		Sleeping  string
		Stopped   string
		Suspended string
		Zombie    string
		Idle      string
		Waiting   string
		Unknown   string
	}

	Common struct {
		Yes     string
		No      string
		OK      string
		Cancel  string
		Close   string
		Bytes   string
		Unknown string
	}
}

// For returns the strings of a language, English for one this build does
// not have.
func For(language Language) *Strings {
	switch language {
	case Chinese:
		return &zhHans
	default:
		return &english
	}
}

var english = Strings{
	App: struct {
		Name     string
		Settings string
	}{
		Name:     "SysKit",
		Settings: "Settings",
	},
	Tray: struct {
		Open         string
		Settings     string
		CheckUpdates string
		Quit         string
	}{
		Open:         "Open SysKit",
		Settings:     "Settings…",
		CheckUpdates: "Check for Updates…",
		Quit:         "Quit SysKit",
	},
	Pages: struct {
		Overview  string
		Processes string
		Ports     string
		Network   string
		Files     string
		Hosts     string
		SSH       string
		Handles   string
		Settings  string
	}{
		Overview:  "Overview",
		Processes: "Processes",
		Ports:     "Ports",
		Network:   "Network",
		Files:     "Files",
		Hosts:     "Hosts",
		SSH:       "SSH",
		Handles:   "Handles",
		Settings:  "Settings",
	},
	Chrome: struct {
		Search           string
		SearchHint       string
		Refresh          string
		ExportCSV        string
		AutoRefresh      string
		AutoRefreshHint  string
		Columns          string
		ExpandAll        string
		CollapseAll      string
		ToggleSidebar    string
		Stop             string
		ForceStop        string
		Loading          string
		Copy             string
		Copied           string
		Live             string
		LiveHint         string
		View             string
		Tree             string
		List             string
		ExportFailed     string
		ExportCSVDialog  string
		SettingsNotSaved string
	}{
		Search:           "Search",
		SearchHint:       "Filter what is shown",
		Refresh:          "Refresh",
		ExportCSV:        "Export CSV",
		ExportFailed:     "Export failed",
		ExportCSVDialog:  "Export as CSV",
		SettingsNotSaved: "Settings not saved",
		AutoRefresh:      "Auto-refresh",
		AutoRefreshHint:  "Collect again every few seconds",
		Columns:          "Columns",
		ExpandAll:        "Expand all",
		CollapseAll:      "Collapse all",
		ToggleSidebar:    "Show or hide the sidebar",
		Stop:             "Stop",
		ForceStop:        "Force stop",
		Loading:          "Loading",
		Copy:             "Copy",
		Copied:           "Copied",
		Live:             "Live",
		LiveHint:         "Updates while this window is in front",
		View:             "View",
		Tree:             "Tree",
		List:             "List",
	},
	Status: struct {
		Loading   string
		Failed    string
		Cancelled string
		NotLoaded string
		Partial   string
		Rows      string
		Of        string
	}{
		Loading:   "Loading",
		Failed:    "Failed",
		Cancelled: "Cancelled",
		NotLoaded: "Not loaded",
		Partial:   "partial",
		Rows:      "rows",
		Of:        "of",
	},
	Overview: struct {
		Processes                string
		TCPPorts                 string
		UDPPorts                 string
		Connections              string
		TopMemory                string
		TopCPU                   string
		TopDisk                  string
		TopNetwork               string
		NoMemory                 string
		Hint                     string
		NothingRanked            string
		NetworkTitle             string
		NetworkRecv              string
		NetworkSend              string
		NetworkSinceBoot         string
		NetworkNotMeasured       string
		NetworkPerAppNotMeasured string
		NetworkPerAppFailed      string
	}{
		Processes:                "Processes",
		TCPPorts:                 "TCP ports",
		UDPPorts:                 "UDP ports",
		Connections:              "Connections",
		TopMemory:                "Largest resident sets",
		TopCPU:                   "Busiest processors",
		TopDisk:                  "Most disk I/O",
		TopNetwork:               "Most network traffic",
		NoMemory:                 "No process memory reported.",
		NothingRanked:            "Nothing to rank here.",
		NetworkTitle:             "Network throughput",
		NetworkRecv:              "Received",
		NetworkSend:              "Sent",
		NetworkSinceBoot:         "since boot",
		NetworkNotMeasured:       "Not measured: this platform reports no network counters.",
		NetworkPerAppNotMeasured: "Machine-wide only: this platform reports no per-application counters.",
		NetworkPerAppFailed:      "Per-application counters could not be read this time; the figures cover the machine.",
		Hint:                     "Refresh to summarize this machine.",
	},
	Tables: struct {
		PID         string
		PPID        string
		Name        string
		CPU         string
		Memory      string
		DiskRead    string
		DiskWrite   string
		Connections string
		User        string
		Status      string
		Protocol    string
		Local       string
		Port        string
		Remote      string
		State       string
		Process     string
		FD          string
		Access      string
		Type        string
		ID          string
		Path        string
		Table       string
		Threads     string
		Started     string
		Executable  string
		Cmdline     string
		Actions     string
	}{
		PID:         "PID",
		PPID:        "PPID",
		Name:        "Name",
		CPU:         "CPU %",
		Memory:      "Memory",
		DiskRead:    "Disk ↓",
		DiskWrite:   "Disk ↑",
		Connections: "Conns",
		User:        "User",
		Status:      "Status",
		Protocol:    "Protocol",
		Local:       "Local",
		Port:        "Port",
		Remote:      "Remote",
		State:       "State",
		Process:     "Process",
		FD:          "FD",
		Access:      "Access",
		Type:        "Type",
		ID:          "ID",
		Path:        "Path",
		Table:       "Table",
		Threads:     "Threads",
		Started:     "Started",
		Executable:  "Executable",
		Cmdline:     "Command line",
		Actions:     "Actions",
	},
	Details: struct {
		Title     string
		Show      string
		Hide      string
		ParentPID string
		Kill      string
		KillHint  string
	}{
		Title:     "Details",
		Show:      "Show details",
		Hide:      "Hide details",
		ParentPID: "Parent PID",
		Kill:      "Terminate",
		KillHint:  "Ask the process to exit",
	},
	Empty: struct {
		NothingMatches       string
		NothingMatchesDetail string
		NotCollected         string
		NotCollectedHint     string
		Refused              string
		RefusedHint          string
		NothingToShow        string
		AskQuestion          string
		AskQuestionHint      string
		CouldNotAnswer       string
		CouldNotAnswerHint   string
		PartialNothing       string
		PartialNothingHint   string
	}{
		NothingMatches:       "Nothing matches",
		NothingMatchesDetail: "No %s contain %q.",
		NotCollected:         "Nothing collected yet",
		NotCollectedHint:     "Refresh to load.",
		Refused:              "Could not read everything",
		RefusedHint:          "The system refused part of the scan, so this list may be incomplete.",
		NothingToShow:        "Nothing to show",
		AskQuestion:          "Ask a question",
		AskQuestionHint:      "Enter a path or a process ID, then choose Find.",
		CouldNotAnswer:       "Could not answer the question",
		CouldNotAnswerHint:   "The question failed; the reason is beside the page title.",
		PartialNothing:       "Nothing shown answers this",
		PartialNothingHint:   "Part of the scan could not be read, so the answer may be incomplete.",
	},
	Files: struct {
		ByPath      string
		ByProcess   string
		Path        string
		PathHint    string
		PIDHint     string
		Find        string
		Browse      string
		BrowseTitle string
		ByHandle    string
	}{
		ByPath:      "Who owns a path",
		ByProcess:   "What a process holds",
		ByHandle:    "What a process holds as handles",
		Path:        "Path",
		PathHint:    "Choose a file or a folder",
		PIDHint:     "Process ID",
		Find:        "Find",
		Browse:      "Choose…",
		BrowseTitle: "Choose a file or a folder",
	},
	Release: struct {
		Button      string
		Hint        string
		Title       string
		Message     string
		Detail      string
		Confirm     string
		Succeeded   string
		Failed      string
		NotOwned    string
		Unsupported string
		Stale       string
		Self        string
	}{
		Button:      "Release",
		Hint:        "Close the process's handle to this file",
		Title:       "Release this file?",
		Message:     "Close the handle %s holds on %s (PID %d).",
		Detail:      "The file is freed without ending the process. A program that keeps using the closed handle may fail or crash, so release a handle only when you know the program can go on without it.",
		Confirm:     "Close handle",
		Succeeded:   "Released %s from %s (PID %d).",
		Failed:      "The file could not be released: %v",
		NotOwned:    "The process belongs to another user; SysKit releases only your own processes.",
		Unsupported: "This platform cannot close a file handle.",
		Stale:       "The handle no longer names that file; refresh and try again.",
		Self:        "SysKit does not release its own handles.",
	},
	Hosts: struct {
		Path                  string
		Reload                string
		List                  string
		Raw                   string
		Add                   string
		Enabled               string
		Address               string
		Names                 string
		Comment               string
		Delete                string
		Discard               string
		Save                  string
		SaveHint              string
		NoChanges             string
		Unsaved               string
		Blocked               string
		Problems              string
		Warnings              string
		Saved                 string
		SaveFailed            string
		Unavailable           string
		ElevationCancelled    string
		ElevationUnavailable  string
		ChangedOutside        string
		LoadFailed            string
		BadAddress            string
		NoNames               string
		BadName               string
		NameTooLong           string
		Duplicate             string
		NameMultipleAddresses string
		DiscardTitle          string
		DiscardMessage        string
	}{
		Path:                  "Path",
		Reload:                "Reload",
		List:                  "List",
		Raw:                   "Raw text",
		Add:                   "Add mapping",
		Enabled:               "On",
		Address:               "Address",
		Names:                 "Hostnames",
		Comment:               "Comment",
		Delete:                "Delete",
		Discard:               "Discard changes",
		Save:                  "Save",
		SaveHint:              "Saving asks the system for administrator permission",
		NoChanges:             "No unsaved changes",
		Unsaved:               "Unsaved changes",
		Blocked:               "Fix the problems to save",
		Problems:              "%d problems",
		Warnings:              "%d warnings",
		Saved:                 "The hosts file was saved.",
		SaveFailed:            "The hosts file was not saved: %v",
		Unavailable:           "This platform has no hosts file to manage.",
		ElevationCancelled:    "The permission prompt was dismissed, so nothing was written.",
		ElevationUnavailable:  "This build cannot ask for the permission a save needs.",
		ChangedOutside:        "The hosts file changed outside SysKit; reload it before saving.",
		LoadFailed:            "The hosts file could not be read: %v",
		BadAddress:            "Address %q is not an IP",
		NoNames:               "An entry names no hostnames",
		BadName:               "Hostname %q is not valid",
		NameTooLong:           "A hostname is too long",
		Duplicate:             "An entry repeats another",
		NameMultipleAddresses: "%s points at %s and %s; the first wins",
		DiscardTitle:          "Discard unsaved changes?",
		DiscardMessage:        "Your edits will be lost; the page reloads the file from disk.",
	},
	SSH: struct {
		Path                   string
		Reload                 string
		Generate               string
		Name                   string
		Managed                string
		Type                   string
		Fingerprint            string
		Permissions            string
		Agent                  string
		CopyPublic             string
		CommandTitle           string
		CommonCommands         string
		CommonHint             string
		CmdGenerate            string
		CmdInstall             string
		CmdLogin               string
		CmdLocal               string
		CmdRemote              string
		CmdDynamic             string
		CmdKeepAlive           string
		CmdEffective           string
		Empty                  string
		EmptyHint              string
		Unavailable            string
		LoadFailed             string
		GenerateTitle          string
		Purpose                string
		PurposeHint            string
		Algorithm              string
		Comment                string
		CommentHint            string
		Passphrase             string
		PassphraseHint         string
		Create                 string
		GeneratedTitle         string
		GeneratedHint          string
		NameInvalid            string
		NameExists             string
		AlgorithmRefused       string
		GenerateFailed         string
		Encrypted              string
		PermOwner              string
		PermOpen               string
		PermUnknown            string
		AgentHeld              string
		AgentNot               string
		AgentUnknown           string
		Keys                   string
		Hosts                  string
		Edit                   string
		EditTitle              string
		NewName                string
		NewNameHint            string
		OldPassphrase          string
		OldPassphraseHint      string
		NewPassphrase          string
		NewPassphraseHint      string
		NewPassphraseKeep      string
		RemovePassphrase       string
		PassphraseNeeded       string
		Optional               string
		Save                   string
		FixPermissions         string
		DeleteConfirm          string
		KeyInUse               string
		KeyReferenced          string
		KeyUsedByTunnel        string
		HostUsedByTunnel       string
		PassphraseWrong        string
		EditFailed             string
		Saved                  string
		Deleted                string
		ConfigPath             string
		Bind                   string
		Unbind                 string
		Bound                  string
		Unbound                string
		HostInvalid            string
		BindWildcard           string
		HostCol                string
		HostNameCol            string
		IdentityCol            string
		UserCol                string
		PortCol                string
		NoHosts                string
		NoHostsHint            string
		NewHost                string
		EditHost               string
		HostExists             string
		NoKey                  string
		DeleteHostTitle        string
		DeleteHostConfirm      string
		HostsManagedHint       string
		BindTitle              string
		BindIncludeNote        string
		BindFailed             string
		BindRemoteHint         string
		TunnelAuthHint         string
		TunnelAuthFailed       string
		TunnelHostKeyFailed    string
		UnbindConfirmTitle     string
		UnbindConfirm          string
		Passwordless           string
		Diagnose               string
		DiagnoseHint           string
		RemoteTitle            string
		DiagnoseTitle          string
		DiagnoseHostKeyUnknown string
		AlertTitle             string
		RemoteUser             string
		RemoteKey              string
		RemotePassword         string
		RemotePassphrase       string
		RemoteConnect          string
		RemoteRun              string
		RemoteFingerprint      string
		RemoteTrust            string
		RemoteChanged          string
		RemoteInstalled        string
		RemoteVerified         string
		RemoteVerifyFailed     string
		RemoteVerifyUnknown    string
		RemoteFailed           string
		RemoteNoKeys           string
		RemoteAuthMissing      string
		SelectedKey            string
		StepResolve            string
		StepConnect            string
		StepHandshake          string
		StepAuth               string
		Tunnels                string
		NewTunnel              string
		TunnelLog              string
		TunnelLogTitle         string
		NoLog                  string
		TunnelTest             string
		TunnelTestOK           string
		TunnelTestFailed       string
		TunnelTestRemoteHint   string
		TunnelTestNotRunning   string
		Kind                   string
		TunnelLocal            string
		TunnelRemote           string
		TunnelDynamic          string
		BindAddress            string
		Target                 string
		TunnelHost             string
		Start                  string
		Stop                   string
		Running                string
		Stopped                string
		LastLine               string
		NoTunnels              string
		NoTunnelsHint          string
		DeleteTunnelTitle      string
		DeleteTunnelConfirm    string
		ExposeTitle            string
		ExposeBody             string
		ExposeAccept           string
		TunnelFailed           string
		TunnelNameTaken        string
		TunnelRunning          string
		TunnelPortInUse        string
		EditTunnel             string
		TunnelStarted          string
		TunnelStopped          string
		TunnelExited           string
	}{
		Path:                   "Key directory",
		Reload:                 "Reload",
		Generate:               "Generate key",
		Name:                   "Name",
		Managed:                "Generated here",
		Type:                   "Type",
		Fingerprint:            "Fingerprint",
		Permissions:            "Permissions",
		Agent:                  "ssh-agent",
		CopyPublic:             "Copy public key",
		CommandTitle:           "Equivalent command",
		CommonCommands:         "Common commands",
		CommonHint:             "Copy a command and run it in your shell.",
		CmdGenerate:            "Generate a key",
		CmdInstall:             "Install a public key (passwordless)",
		CmdLogin:               "Log in with one key only",
		CmdLocal:               "Local port forward",
		CmdRemote:              "Remote port forward",
		CmdDynamic:             "SOCKS proxy",
		CmdKeepAlive:           "Keep a connection alive",
		CmdEffective:           "Show the effective config",
		Empty:                  "No ssh keys were found",
		EmptyHint:              "There is no private key in the ssh directory or in the managed one; generate one for the service you use.",
		Unavailable:            "This build cannot read an ssh directory on this machine.",
		LoadFailed:             "Could not read the keys: %v",
		GenerateTitle:          "Generate an ssh key",
		Purpose:                "Purpose",
		PurposeHint:            "A short name, as github_work",
		Algorithm:              "Algorithm",
		Comment:                "Comment",
		CommentHint:            "Usually user@host",
		Passphrase:             "Passphrase",
		PassphraseHint:         "Optional; empty means no passphrase",
		Create:                 "Generate",
		GeneratedTitle:         "Public key",
		GeneratedHint:          "Copy it into the SSH keys settings of the service.",
		NameInvalid:            "The name may only use lowercase letters, digits, - and _.",
		NameExists:             "A key with that name already exists.",
		AlgorithmRefused:       "That algorithm is not supported.",
		GenerateFailed:         "The key could not be generated: %v",
		Encrypted:              "Encrypted",
		PermOwner:              "Owner only",
		PermOpen:               "Too open (%s)",
		PermUnknown:            "Unknown",
		AgentHeld:              "Loaded",
		AgentNot:               "Not loaded",
		AgentUnknown:           "Unknown",
		Keys:                   "Keys",
		Hosts:                  "Hosts",
		Edit:                   "Edit",
		EditTitle:              "Edit ssh key",
		NewName:                "New name",
		NewNameHint:            "Leave empty to keep the name",
		OldPassphrase:          "Current passphrase",
		OldPassphraseHint:      "Needed to change an encrypted key",
		NewPassphrase:          "New passphrase",
		NewPassphraseHint:      "Leave empty for no passphrase",
		NewPassphraseKeep:      "Leave empty to keep the current one",
		RemovePassphrase:       "Remove passphrase",
		PassphraseNeeded:       "Enter the current passphrase to change this key.",
		Optional:               "Optional",
		Save:                   "Save",
		FixPermissions:         "Fix permissions",
		DeleteConfirm:          "Delete this key? A timestamped backup is kept.",
		KeyInUse:               "A host is bound to this key; unbind it first.",
		KeyReferenced:          "Your own ssh config names this key; update that file before renaming or deleting it.",
		KeyUsedByTunnel:        "A tunnel preset uses this key; change or delete that preset first.",
		HostUsedByTunnel:       "A tunnel preset uses this host; change or delete that preset first.",
		PassphraseWrong:        "The passphrase does not open the key.",
		EditFailed:             "Could not change the key: %v",
		Saved:                  "Saved",
		Deleted:                "Deleted",
		ConfigPath:             "Config file",
		Bind:                   "Bind key",
		Unbind:                 "Unbind",
		Bound:                  "Bound",
		Unbound:                "Unbound",
		HostInvalid:            "The host is not a plain name or pattern.",
		BindWildcard:           "A wildcard Host pattern cannot carry a key binding; add the host itself instead.",
		HostCol:                "Host",
		HostNameCol:            "HostName",
		IdentityCol:            "IdentityFile",
		UserCol:                "User",
		PortCol:                "Port",
		NoHosts:                "No hosts were found",
		NoHostsHint:            "Neither the ssh config nor the managed file names a host.",
		NewHost:                "New host",
		EditHost:               "Edit host",
		HostExists:             "A host with this pattern already exists.",
		NoKey:                  "No key",
		DeleteHostTitle:        "Delete host %s?",
		DeleteHostConfirm:      "The host and its key binding are removed from the config this tool wrote.",
		HostsManagedHint:       "Only hosts this tool added can be edited.",
		BindTitle:              "Choose a key for %s",
		BindIncludeNote:        "The first binding adds an Include line at the end of %s, after a backup.",
		BindFailed:             "Could not bind the key: %v",
		BindRemoteHint:         "The binding is local; install the key on the host to log in without a password.",
		TunnelAuthHint:         "Tunnels connect with BatchMode: the host must accept one of this machine's keys and its host key must be known, so set up passwordless login or run a check first.",
		TunnelAuthFailed:       "Login refused",
		TunnelHostKeyFailed:    "Unknown host key",
		UnbindConfirmTitle:     "Unbind %s?",
		UnbindConfirm:          "This removes the key binding this tool wrote for %s.",
		Passwordless:           "Passwordless login",
		Diagnose:               "Verify",
		DiagnoseHint:           "Walk resolve, connect, handshake and login with the dialog's fields; leave the password empty to check the key alone.",
		RemoteTitle:            "Set up passwordless login for %s",
		DiagnoseTitle:          "Verify %s",
		DiagnoseHostKeyUnknown: "The server key is not in known_hosts, so the check cannot go on. Run passwordless setup first: it shows the key and records it.",
		AlertTitle:             "Security notice",
		RemoteUser:             "Login user",
		RemoteKey:              "Key",
		RemotePassword:         "Password",
		RemotePassphrase:       "Key passphrase",
		RemoteConnect:          "Connect and install",
		RemoteRun:              "Start check",
		RemoteFingerprint:      "The server key is not known yet:\n%s\nTrust it and install?",
		RemoteTrust:            "Trust and install",
		RemoteChanged:          "The server host key differs from known_hosts; this tool does not override it.",
		RemoteInstalled:        "The key was installed, the host key recorded, and the key bound here.",
		RemoteVerified:         " Key-only login verified.",
		RemoteVerifyFailed:     "The key is installed, but key-only login still fails: %v",
		RemoteVerifyUnknown:    "The server key was not recognized after it was recorded; check known_hosts.",
		RemoteFailed:           "Failed: %v",
		RemoteNoKeys:           "Generate a key first.",
		RemoteAuthMissing:      "A password or a key is needed to log in.",
		SelectedKey:            "Using %s",
		StepResolve:            "Resolve",
		StepConnect:            "Connect",
		StepHandshake:          "Handshake",
		StepAuth:               "Authenticate",
		Tunnels:                "Tunnels",
		NewTunnel:              "New tunnel",
		TunnelLog:              "Log",
		TunnelLogTitle:         "Tunnel log: %s",
		NoLog:                  "No output yet.",
		TunnelTest:             "Test",
		TunnelTestOK:           "The listening port accepts connections.",
		TunnelTestFailed:       "The listening port does not accept connections: %v",
		TunnelTestRemoteHint:   "A remote tunnel listens on the server; while it runs, the listener exists.",
		TunnelTestNotRunning:   "Start the tunnel before testing it.",
		Kind:                   "Type",
		TunnelLocal:            "Local (-L)",
		TunnelRemote:           "Remote (-R)",
		TunnelDynamic:          "Dynamic (-D)",
		BindAddress:            "Bind address",
		Target:                 "Target",
		TunnelHost:             "SSH host",
		Start:                  "Start",
		Stop:                   "Stop",
		Running:                "Running",
		Stopped:                "Stopped",
		LastLine:               "Last output",
		NoTunnels:              "No tunnels yet",
		NoTunnelsHint:          "A tunnel forwards a port through one of your ssh hosts.",
		DeleteTunnelTitle:      "Delete tunnel %s?",
		DeleteTunnelConfirm:    "The preset is removed. A running tunnel must be stopped first.",
		ExposeTitle:            "Expose %s?",
		ExposeBody:             "The tunnel listens on %s, which other machines can reach. Bind loopback unless you mean to share it.",
		ExposeAccept:           "Start anyway",
		TunnelFailed:           "Tunnel failed: %v",
		TunnelNameTaken:        "A tunnel with that name already exists.",
		TunnelRunning:          "Stop the tunnel first.",
		TunnelPortInUse:        "The bind port is in use.",
		EditTunnel:             "Edit tunnel",
		TunnelStarted:          "Tunnel started",
		TunnelStopped:          "Tunnel stopped",
		TunnelExited:           "Tunnel %s stopped unexpectedly",
	},
	Handles: struct {
		Load    string
		PIDHint string
	}{
		Load:    "Load",
		PIDHint: "Process ID",
	},
	Ports: struct {
		View              string
		ByApp             string
		ByProcess         string
		AllPorts          string
		Apps              string
		NoPorts           string
		CopyPort          string
		AllInterfaces     string
		Localhost         string
		UnknownOwner      string
		Port              string
		Ports             string
		NoPortsForProcess string
	}{
		View:              "Group by",
		ByApp:             "Application",
		ByProcess:         "Process tree",
		AllPorts:          "All ports",
		Apps:              "applications",
		NoPorts:           "No ports held open",
		NoPortsForProcess: "no ports",
		AllInterfaces:     "All interfaces",
		Localhost:         "Localhost",
		UnknownOwner:      "Unknown owner",
		Port:              "port",
		Ports:             "ports",
		CopyPort:          "Copy port",
	},
	Kill: struct {
		Title           string
		Message         string
		Detail          string
		Confirm         string
		Force           string
		ForceDetail     string
		Cancel          string
		NotOwned        string
		Failed          string
		Succeeded       string
		NotRunning      string
		Unsupported     string
		GroupTitle      string
		GroupMessage    string
		GroupDetail     string
		ConfirmAll      string
		ConfirmAllShort string
		GroupEnded      string
		GroupRefused    string
		GroupFailed     string
	}{
		Title:           "Terminate process?",
		Message:         "%s (PID %d) will be asked to exit.",
		Detail:          "Unsaved work in that process may be lost. This cannot be undone.",
		Confirm:         "Terminate process",
		Force:           "Force quit",
		ForceDetail:     "The process did not exit. Forcing it may corrupt its files.",
		Cancel:          "Cancel",
		NotOwned:        "That process belongs to another user. SysKit only ends processes you own.",
		Failed:          "Could not terminate the process: %v",
		Succeeded:       "%s (PID %d) exited.",
		NotRunning:      "%s (PID %d) was no longer running.",
		Unsupported:     "This platform has no polite request; ending the process takes a forced quit.",
		GroupTitle:      "Terminate these processes?",
		GroupMessage:    "%s runs %d processes, and all of them will be asked to exit.",
		GroupDetail:     "Unsaved work in any of them may be lost. This cannot be undone.",
		ConfirmAll:      "Terminate all",
		ConfirmAllShort: "End all",
		GroupEnded:      "%s: %d exited",
		GroupRefused:    "%d refused (another user)",
		GroupFailed:     "%d failed",
	},
	Settings: struct {
		Title          string
		Appearance     string
		Theme          string
		ThemeSystem    string
		ThemeLight     string
		ThemeDark      string
		Language       string
		LanguageHint   string
		LanguageSystem string
		Data           string
		Refresh        string
		RefreshHint    string
		RefreshOff     string
		Seconds        string
		About          string
		Version        string
		Platform       string
		Build          string
		ConfigPath     string
		Updates        string
		UpdatesHint    string
		CheckUpdates   string
		SaveFailed     string
		UnknownTab     string
	}{
		Title:          "Settings",
		Appearance:     "Appearance",
		Theme:          "Theme",
		ThemeSystem:    "System",
		ThemeLight:     "Light",
		ThemeDark:      "Dark",
		Language:       "Language",
		LanguageHint:   "Applies at once, and is remembered.",
		LanguageSystem: "System",
		Data:           "Data",
		Refresh:        "Auto-refresh every",
		RefreshHint:    "Every two seconds by default, and paused while the window is hidden or in the background.",
		RefreshOff:     "Off",
		Seconds:        "%d s",
		About:          "About",
		Version:        "Version",
		Platform:       "Platform",
		Build:          "Build",
		ConfigPath:     "Settings file",
		Updates:        "Updates",
		UpdatesHint:    "SysKit checks for a newer build shortly after it starts, and once a day.",
		CheckUpdates:   "Check for updates",
		SaveFailed:     "Settings could not be saved: %v",
		UnknownTab:     "The saved page %q does not exist; showing the overview.",
	},
	ProcessState: struct {
		Running   string
		Sleeping  string
		Stopped   string
		Suspended string
		Zombie    string
		Idle      string
		Waiting   string
		Unknown   string
	}{
		Running:   "Running",
		Sleeping:  "Sleeping",
		Stopped:   "Stopped",
		Suspended: "Suspended",
		Zombie:    "Zombie",
		Idle:      "Idle",
		Waiting:   "Waiting",
		Unknown:   "Unknown",
	},
	Common: struct {
		Yes     string
		No      string
		OK      string
		Cancel  string
		Close   string
		Bytes   string
		Unknown string
	}{
		Yes:     "Yes",
		No:      "No",
		OK:      "OK",
		Cancel:  "Cancel",
		Close:   "Close",
		Bytes:   "B",
		Unknown: "unknown",
	},
}

var zhHans = Strings{
	App: struct {
		Name     string
		Settings string
	}{
		Name:     "SysKit",
		Settings: "设置",
	},
	Tray: struct {
		Open         string
		Settings     string
		CheckUpdates string
		Quit         string
	}{
		Open:         "打开 SysKit",
		Settings:     "设置…",
		CheckUpdates: "检查更新…",
		Quit:         "退出 SysKit",
	},
	Pages: struct {
		Overview  string
		Processes string
		Ports     string
		Network   string
		Files     string
		Hosts     string
		SSH       string
		Handles   string
		Settings  string
	}{
		Overview:  "概览",
		Processes: "进程",
		Ports:     "端口",
		Network:   "网络",
		Files:     "文件",
		Hosts:     "主机",
		SSH:       "SSH",
		Handles:   "句柄",
		Settings:  "设置",
	},
	Chrome: struct {
		Search           string
		SearchHint       string
		Refresh          string
		ExportCSV        string
		AutoRefresh      string
		AutoRefreshHint  string
		Columns          string
		ExpandAll        string
		CollapseAll      string
		ToggleSidebar    string
		Stop             string
		ForceStop        string
		Loading          string
		Copy             string
		Copied           string
		Live             string
		LiveHint         string
		View             string
		Tree             string
		List             string
		ExportFailed     string
		ExportCSVDialog  string
		SettingsNotSaved string
	}{
		Search:           "搜索",
		SearchHint:       "过滤当前列表",
		Refresh:          "刷新",
		ExportCSV:        "导出 CSV",
		ExportFailed:     "导出失败",
		ExportCSVDialog:  "导出为 CSV",
		SettingsNotSaved: "设置未保存",
		AutoRefresh:      "自动刷新",
		AutoRefreshHint:  "每隔几秒重新采集一次",
		Columns:          "列",
		ExpandAll:        "全部展开",
		CollapseAll:      "全部折叠",
		ToggleSidebar:    "显示或隐藏侧栏",
		Stop:             "停止",
		ForceStop:        "强制停止",
		Loading:          "加载中",
		Copy:             "复制",
		Copied:           "已复制",
		Live:             "实时",
		LiveHint:         "窗口在前台时自动更新",
		View:             "视图",
		Tree:             "树状",
		List:             "列表",
	},
	Status: struct {
		Loading   string
		Failed    string
		Cancelled string
		NotLoaded string
		Partial   string
		Rows      string
		Of        string
	}{
		Loading:   "加载中",
		Failed:    "失败",
		Cancelled: "已取消",
		NotLoaded: "未加载",
		Partial:   "部分",
		Rows:      "条",
		Of:        "/",
	},
	Overview: struct {
		Processes                string
		TCPPorts                 string
		UDPPorts                 string
		Connections              string
		TopMemory                string
		TopCPU                   string
		TopDisk                  string
		TopNetwork               string
		NoMemory                 string
		Hint                     string
		NothingRanked            string
		NetworkTitle             string
		NetworkRecv              string
		NetworkSend              string
		NetworkSinceBoot         string
		NetworkNotMeasured       string
		NetworkPerAppNotMeasured string
		NetworkPerAppFailed      string
	}{
		Processes:                "进程",
		TCPPorts:                 "TCP 端口",
		UDPPorts:                 "UDP 端口",
		Connections:              "连接",
		TopMemory:                "内存占用最高",
		TopCPU:                   "CPU 占用最高",
		TopDisk:                  "磁盘读写最多",
		TopNetwork:               "网络流量最多",
		NoMemory:                 "未获取到进程内存信息。",
		NothingRanked:            "该项暂无可排序数据。",
		NetworkTitle:             "网络吞吐",
		NetworkRecv:              "接收",
		NetworkSend:              "发送",
		NetworkSinceBoot:         "自启动以来",
		NetworkNotMeasured:       "未采集：当前平台没有可用的网络计数器。",
		NetworkPerAppNotMeasured: "仅整机：当前平台没有按应用统计的网络计数器。",
		NetworkPerAppFailed:      "本次未能读取按应用流量，以上为整机数据。",
		Hint:                     "点击刷新以汇总本机状态。",
	},
	Tables: struct {
		PID         string
		PPID        string
		Name        string
		CPU         string
		Memory      string
		DiskRead    string
		DiskWrite   string
		Connections string
		User        string
		Status      string
		Protocol    string
		Local       string
		Port        string
		Remote      string
		State       string
		Process     string
		FD          string
		Access      string
		Type        string
		ID          string
		Path        string
		Table       string
		Threads     string
		Started     string
		Executable  string
		Cmdline     string
		Actions     string
	}{
		PID:         "PID",
		PPID:        "父进程 PID",
		Name:        "名称",
		CPU:         "CPU %",
		Memory:      "内存",
		DiskRead:    "磁盘↓",
		DiskWrite:   "磁盘↑",
		Connections: "连接数",
		User:        "用户",
		Status:      "状态",
		Protocol:    "协议",
		Local:       "本地地址",
		Port:        "端口",
		Remote:      "远程地址",
		State:       "状态",
		Process:     "进程",
		FD:          "描述符",
		Access:      "访问",
		Type:        "类型",
		ID:          "编号",
		Path:        "路径",
		Table:       "表格",
		Threads:     "线程数",
		Started:     "启动时间",
		Executable:  "可执行文件",
		Cmdline:     "命令行",
		Actions:     "操作",
	},
	Details: struct {
		Title     string
		Show      string
		Hide      string
		ParentPID string
		Kill      string
		KillHint  string
	}{
		Title:     "详细信息",
		Show:      "显示详情",
		Hide:      "隐藏详情",
		ParentPID: "父进程 PID",
		Kill:      "结束进程",
		KillHint:  "请求该进程退出",
	},
	Empty: struct {
		NothingMatches       string
		NothingMatchesDetail string
		NotCollected         string
		NotCollectedHint     string
		Refused              string
		RefusedHint          string
		NothingToShow        string
		AskQuestion          string
		AskQuestionHint      string
		CouldNotAnswer       string
		CouldNotAnswerHint   string
		PartialNothing       string
		PartialNothingHint   string
	}{
		NothingMatches:       "没有匹配项",
		NothingMatchesDetail: "没有%s包含“%s”。",
		NotCollected:         "尚未采集",
		NotCollectedHint:     "点击刷新以加载。",
		Refused:              "部分内容无法读取",
		RefusedHint:          "系统拒绝了部分扫描请求，因此该列表可能不完整。",
		NothingToShow:        "暂无内容",
		AskQuestion:          "请先提出查询",
		AskQuestionHint:      "输入路径或进程 ID，然后点击查找。",
		CouldNotAnswer:       "无法回答该查询",
		CouldNotAnswerHint:   "查询失败，原因见页面标题旁。",
		PartialNothing:       "没有找到完整结果",
		PartialNothingHint:   "部分内容无法读取，结果可能不完整。",
	},
	Files: struct {
		ByPath      string
		ByProcess   string
		Path        string
		PathHint    string
		PIDHint     string
		Find        string
		Browse      string
		BrowseTitle string
		ByHandle    string
	}{
		ByPath:      "谁占用了该路径",
		ByProcess:   "该进程打开了什么",
		ByHandle:    "该进程持有哪些句柄",
		Path:        "路径",
		PathHint:    "选择文件或文件夹",
		PIDHint:     "进程 ID",
		Find:        "查找",
		Browse:      "选择…",
		BrowseTitle: "选择文件或文件夹",
	},
	Release: struct {
		Button      string
		Hint        string
		Title       string
		Message     string
		Detail      string
		Confirm     string
		Succeeded   string
		Failed      string
		NotOwned    string
		Unsupported string
		Stale       string
		Self        string
	}{
		Button:      "解除占用",
		Hint:        "关闭该进程对这个文件的句柄",
		Title:       "解除文件占用？",
		Message:     "将关闭 %s 对 %s 的句柄（PID %d）。",
		Detail:      "只关闭句柄、不结束进程。若该程序之后仍使用这个已关闭的句柄，可能报错甚至崩溃，请确认它能继续运行再解除。",
		Confirm:     "关闭句柄",
		Succeeded:   "已解除 %s 对 %s 的占用（PID %d）。",
		Failed:      "未能解除占用：%v",
		NotOwned:    "该进程属于其他用户；SysKit 只能解除你自己进程的占用。",
		Unsupported: "当前平台不支持关闭文件句柄。",
		Stale:       "该句柄已不再指向那个文件，请刷新后重试。",
		Self:        "SysKit 不会关闭自己持有的句柄。",
	},
	Hosts: struct {
		Path                  string
		Reload                string
		List                  string
		Raw                   string
		Add                   string
		Enabled               string
		Address               string
		Names                 string
		Comment               string
		Delete                string
		Discard               string
		Save                  string
		SaveHint              string
		NoChanges             string
		Unsaved               string
		Blocked               string
		Problems              string
		Warnings              string
		Saved                 string
		SaveFailed            string
		Unavailable           string
		ElevationCancelled    string
		ElevationUnavailable  string
		ChangedOutside        string
		LoadFailed            string
		BadAddress            string
		NoNames               string
		BadName               string
		NameTooLong           string
		Duplicate             string
		NameMultipleAddresses string
		DiscardTitle          string
		DiscardMessage        string
	}{
		Path:                  "路径",
		Reload:                "重新加载",
		List:                  "列表",
		Raw:                   "原文",
		Add:                   "添加映射",
		Enabled:               "启用",
		Address:               "地址",
		Names:                 "主机名",
		Comment:               "注释",
		Delete:                "删除",
		Discard:               "放弃更改",
		Save:                  "保存",
		SaveHint:              "保存时会请求管理员权限",
		NoChanges:             "没有未保存的更改",
		Unsaved:               "有未保存的更改",
		Blocked:               "修复错误后才能保存",
		Problems:              "%d 个错误",
		Warnings:              "%d 个警告",
		Saved:                 "hosts 已保存。",
		SaveFailed:            "未能保存 hosts：%v",
		Unavailable:           "当前平台没有可管理的 hosts 文件。",
		ElevationCancelled:    "权限请求被取消，未写入任何内容。",
		ElevationUnavailable:  "当前构建无法请求保存所需的管理员权限。",
		ChangedOutside:        "hosts 文件已在 SysKit 之外被修改，请先重新加载。",
		LoadFailed:            "无法读取 hosts 文件：%v",
		BadAddress:            "地址 %q 不是 IP",
		NoNames:               "有条目没有主机名",
		BadName:               "主机名 %q 无效",
		NameTooLong:           "主机名过长",
		Duplicate:             "有条目重复",
		NameMultipleAddresses: "%s 指向 %s 与 %s，生效的是第一个",
		DiscardTitle:          "放弃未保存的更改？",
		DiscardMessage:        "你的修改将丢失，页面会从磁盘重新读取文件。",
	},
	SSH: struct {
		Path                   string
		Reload                 string
		Generate               string
		Name                   string
		Managed                string
		Type                   string
		Fingerprint            string
		Permissions            string
		Agent                  string
		CopyPublic             string
		CommandTitle           string
		CommonCommands         string
		CommonHint             string
		CmdGenerate            string
		CmdInstall             string
		CmdLogin               string
		CmdLocal               string
		CmdRemote              string
		CmdDynamic             string
		CmdKeepAlive           string
		CmdEffective           string
		Empty                  string
		EmptyHint              string
		Unavailable            string
		LoadFailed             string
		GenerateTitle          string
		Purpose                string
		PurposeHint            string
		Algorithm              string
		Comment                string
		CommentHint            string
		Passphrase             string
		PassphraseHint         string
		Create                 string
		GeneratedTitle         string
		GeneratedHint          string
		NameInvalid            string
		NameExists             string
		AlgorithmRefused       string
		GenerateFailed         string
		Encrypted              string
		PermOwner              string
		PermOpen               string
		PermUnknown            string
		AgentHeld              string
		AgentNot               string
		AgentUnknown           string
		Keys                   string
		Hosts                  string
		Edit                   string
		EditTitle              string
		NewName                string
		NewNameHint            string
		OldPassphrase          string
		OldPassphraseHint      string
		NewPassphrase          string
		NewPassphraseHint      string
		NewPassphraseKeep      string
		RemovePassphrase       string
		PassphraseNeeded       string
		Optional               string
		Save                   string
		FixPermissions         string
		DeleteConfirm          string
		KeyInUse               string
		KeyReferenced          string
		KeyUsedByTunnel        string
		HostUsedByTunnel       string
		PassphraseWrong        string
		EditFailed             string
		Saved                  string
		Deleted                string
		ConfigPath             string
		Bind                   string
		Unbind                 string
		Bound                  string
		Unbound                string
		HostInvalid            string
		BindWildcard           string
		HostCol                string
		HostNameCol            string
		IdentityCol            string
		UserCol                string
		PortCol                string
		NoHosts                string
		NoHostsHint            string
		NewHost                string
		EditHost               string
		HostExists             string
		NoKey                  string
		DeleteHostTitle        string
		DeleteHostConfirm      string
		HostsManagedHint       string
		BindTitle              string
		BindIncludeNote        string
		BindFailed             string
		BindRemoteHint         string
		TunnelAuthHint         string
		TunnelAuthFailed       string
		TunnelHostKeyFailed    string
		UnbindConfirmTitle     string
		UnbindConfirm          string
		Passwordless           string
		Diagnose               string
		DiagnoseHint           string
		RemoteTitle            string
		DiagnoseTitle          string
		DiagnoseHostKeyUnknown string
		AlertTitle             string
		RemoteUser             string
		RemoteKey              string
		RemotePassword         string
		RemotePassphrase       string
		RemoteConnect          string
		RemoteRun              string
		RemoteFingerprint      string
		RemoteTrust            string
		RemoteChanged          string
		RemoteInstalled        string
		RemoteVerified         string
		RemoteVerifyFailed     string
		RemoteVerifyUnknown    string
		RemoteFailed           string
		RemoteNoKeys           string
		RemoteAuthMissing      string
		SelectedKey            string
		StepResolve            string
		StepConnect            string
		StepHandshake          string
		StepAuth               string
		Tunnels                string
		NewTunnel              string
		TunnelLog              string
		TunnelLogTitle         string
		NoLog                  string
		TunnelTest             string
		TunnelTestOK           string
		TunnelTestFailed       string
		TunnelTestRemoteHint   string
		TunnelTestNotRunning   string
		Kind                   string
		TunnelLocal            string
		TunnelRemote           string
		TunnelDynamic          string
		BindAddress            string
		Target                 string
		TunnelHost             string
		Start                  string
		Stop                   string
		Running                string
		Stopped                string
		LastLine               string
		NoTunnels              string
		NoTunnelsHint          string
		DeleteTunnelTitle      string
		DeleteTunnelConfirm    string
		ExposeTitle            string
		ExposeBody             string
		ExposeAccept           string
		TunnelFailed           string
		TunnelNameTaken        string
		TunnelRunning          string
		TunnelPortInUse        string
		EditTunnel             string
		TunnelStarted          string
		TunnelStopped          string
		TunnelExited           string
	}{
		Path:                   "密钥目录",
		Reload:                 "重新加载",
		Generate:               "生成密钥",
		Name:                   "名称",
		Managed:                "本工具生成",
		Type:                   "类型",
		Fingerprint:            "指纹",
		Permissions:            "权限",
		Agent:                  "ssh-agent",
		CopyPublic:             "复制公钥",
		CommandTitle:           "等效命令",
		CommonCommands:         "常用命令",
		CommonHint:             "复制后在终端里直接执行。",
		CmdGenerate:            "生成密钥",
		CmdInstall:             "安装公钥（免密登录）",
		CmdLogin:               "只用指定密钥登录",
		CmdLocal:               "本地端口转发",
		CmdRemote:              "远程端口转发",
		CmdDynamic:             "动态代理（SOCKS）",
		CmdKeepAlive:           "保持连接（保活）",
		CmdEffective:           "查看生效配置",
		Empty:                  "没有找到 SSH 密钥",
		EmptyHint:              "SSH 目录和托管目录里都没有私钥；可以按用途生成一把。",
		Unavailable:            "这个构建无法在这台机器上读取 SSH 目录。",
		LoadFailed:             "无法读取密钥：%v",
		GenerateTitle:          "生成 SSH 密钥",
		Purpose:                "用途",
		PurposeHint:            "一个短名称，例如 github_work",
		Algorithm:              "算法",
		Comment:                "注释",
		CommentHint:            "通常写 user@host",
		Passphrase:             "口令",
		PassphraseHint:         "可选；留空表示不设口令",
		Create:                 "生成",
		GeneratedTitle:         "公钥",
		GeneratedHint:          "复制后粘贴到服务商的 SSH keys 设置里。",
		NameInvalid:            "名称只能包含小写字母、数字、- 和 _。",
		NameExists:             "同名密钥已存在。",
		AlgorithmRefused:       "不支持该算法。",
		GenerateFailed:         "生成失败：%v",
		Encrypted:              "已加密",
		PermOwner:              "仅本人可读",
		PermOpen:               "过于开放（%s）",
		PermUnknown:            "未知",
		AgentHeld:              "已加载",
		AgentNot:               "未加载",
		AgentUnknown:           "未知",
		Keys:                   "密钥",
		Hosts:                  "主机",
		Edit:                   "编辑",
		EditTitle:              "编辑 SSH 密钥",
		NewName:                "新名称",
		NewNameHint:            "留空表示不改名",
		OldPassphrase:          "当前口令",
		OldPassphraseHint:      "加密的密钥需要它才能修改",
		NewPassphrase:          "新口令",
		NewPassphraseHint:      "留空表示不设口令",
		NewPassphraseKeep:      "留空表示保持当前口令",
		RemovePassphrase:       "移除口令",
		PassphraseNeeded:       "修改加密密钥前，请先填写当前口令。",
		Optional:               "可选",
		Save:                   "保存",
		FixPermissions:         "修复权限",
		DeleteConfirm:          "删除这把密钥？会先保留一份时间戳备份。",
		KeyInUse:               "有主机绑定了这把密钥，请先解绑。",
		KeyReferenced:          "你自己的 ssh 配置引用了这把密钥；重命名或删除前请先修改该配置。",
		KeyUsedByTunnel:        "有隧道预设正在使用这把密钥；请先修改或删除该预设。",
		HostUsedByTunnel:       "有隧道预设正在使用这个主机；请先修改或删除该预设。",
		PassphraseWrong:        "口令不正确。",
		EditFailed:             "修改失败：%v",
		Saved:                  "已保存",
		Deleted:                "已删除",
		ConfigPath:             "配置文件",
		Bind:                   "绑定密钥",
		Unbind:                 "解绑",
		Bound:                  "已绑定",
		Unbound:                "已解绑",
		HostInvalid:            "这个主机名不是普通名称或模式。",
		BindWildcard:           "不能把密钥绑定到通配主机（* 或 ?）；请为具体主机单独创建一条。",
		HostCol:                "主机",
		HostNameCol:            "主机名",
		IdentityCol:            "密钥文件",
		UserCol:                "用户",
		PortCol:                "端口",
		NoHosts:                "没有找到主机",
		NoHostsHint:            "SSH 配置和托管文件里都没有主机。",
		NewHost:                "新建主机",
		EditHost:               "编辑主机",
		HostExists:             "已有同名主机。",
		NoKey:                  "不绑定",
		DeleteHostTitle:        "删除主机「%s」？",
		DeleteHostConfirm:      "会从本工具写入的配置中删除该主机及其密钥绑定。",
		HostsManagedHint:       "只有本工具添加的主机可以编辑。",
		BindTitle:              "为 %s 选择密钥",
		BindIncludeNote:        "首次绑定会在 %s 末尾追加一行 Include，并先备份。",
		BindFailed:             "绑定失败：%v",
		BindRemoteHint:         "绑定只在本机生效；要到服务器免密登录，请先把公钥装到主机上。",
		TunnelAuthHint:         "隧道以 BatchMode 连接：目标必须已接受本机密钥且主机密钥已记录；首次使用请先「免密」或「验证」。",
		TunnelAuthFailed:       "认证被拒",
		TunnelHostKeyFailed:    "主机密钥未知",
		UnbindConfirmTitle:     "解绑 %s？",
		UnbindConfirm:          "会移除本工具为 %s 写入的密钥绑定。",
		Passwordless:           "免密",
		Diagnose:               "验证",
		DiagnoseHint:           "用弹窗字段分步检查解析、连接、握手与认证；密码留空即只验证密钥。",
		RemoteTitle:            "为 %s 设置免密登录",
		DiagnoseTitle:          "验证 %s",
		DiagnoseHostKeyUnknown: "服务器密钥尚未记录在 known_hosts，验证无法继续。请先做一次免密配置：它会展示该密钥并写入记录。",
		AlertTitle:             "安全提醒",
		RemoteUser:             "登录用户",
		RemoteKey:              "密钥",
		RemotePassword:         "密码",
		RemotePassphrase:       "密钥口令",
		RemoteConnect:          "连接并安装",
		RemoteRun:              "开始验证",
		RemoteFingerprint:      "服务器密钥尚未记录：\n%s\n信任它并安装？",
		RemoteTrust:            "信任并安装",
		RemoteChanged:          "服务器主机密钥与 known_hosts 记录不一致，本工具不会覆盖。",
		RemoteInstalled:        "公钥已安装、主机密钥已记录，并在本机完成绑定。",
		RemoteVerified:         " 已用仅密钥登录复检通过。",
		RemoteVerifyFailed:     "公钥已安装，但仅用密钥登录仍失败：%v",
		RemoteVerifyUnknown:    "记录主机密钥后仍未被识别，请检查 known_hosts。",
		RemoteFailed:           "失败：%v",
		RemoteNoKeys:           "请先生成一把密钥。",
		RemoteAuthMissing:      "需要密码或密钥才能登录。",
		SelectedKey:            "使用 %s",
		StepResolve:            "域名解析",
		StepConnect:            "TCP 连接",
		StepHandshake:          "SSH 握手",
		StepAuth:               "认证",
		Tunnels:                "隧道",
		NewTunnel:              "新建隧道",
		TunnelLog:              "日志",
		TunnelLogTitle:         "隧道日志：%s",
		NoLog:                  "还没有输出。",
		TunnelTest:             "测试",
		TunnelTestOK:           "监听端口可连接。",
		TunnelTestFailed:       "监听端口不可连接：%v",
		TunnelTestRemoteHint:   "远程隧道的监听在服务器端；状态为运行中即表示监听已建立。",
		TunnelTestNotRunning:   "先启动隧道再测试。",
		Kind:                   "类型",
		TunnelLocal:            "本地 (-L)",
		TunnelRemote:           "远程 (-R)",
		TunnelDynamic:          "动态 (-D)",
		BindAddress:            "监听地址",
		Target:                 "目标",
		TunnelHost:             "SSH 主机",
		Start:                  "启动",
		Stop:                   "停止",
		Running:                "运行中",
		Stopped:                "已停止",
		LastLine:               "最近输出",
		NoTunnels:              "还没有隧道",
		NoTunnelsHint:          "隧道通过你的 SSH 主机转发端口。",
		DeleteTunnelTitle:      "删除隧道 %s？",
		DeleteTunnelConfirm:    "会删除该预设；运行中的隧道需先停止。",
		ExposeTitle:            "把 %s 暴露到网络？",
		ExposeBody:             "隧道监听 %s，其他机器可以访问。除非确实要共享，否则请只绑定回环地址。",
		ExposeAccept:           "仍然启动",
		TunnelFailed:           "隧道失败：%v",
		TunnelNameTaken:        "同名隧道已存在。",
		TunnelRunning:          "请先停止隧道。",
		TunnelPortInUse:        "监听端口已被占用。",
		EditTunnel:             "编辑隧道",
		TunnelStarted:          "隧道已启动",
		TunnelStopped:          "隧道已停止",
		TunnelExited:           "隧道 %s 意外停止",
	},
	Handles: struct {
		Load    string
		PIDHint string
	}{
		Load:    "加载",
		PIDHint: "进程 ID",
	},
	Ports: struct {
		View              string
		ByApp             string
		ByProcess         string
		AllPorts          string
		Apps              string
		NoPorts           string
		CopyPort          string
		AllInterfaces     string
		Localhost         string
		UnknownOwner      string
		Port              string
		Ports             string
		NoPortsForProcess string
	}{
		View:              "分组方式",
		ByApp:             "按应用",
		ByProcess:         "按进程树",
		AllPorts:          "全部端口",
		Apps:              "个应用",
		NoPorts:           "没有处于打开状态的端口",
		NoPortsForProcess: "无端口",
		AllInterfaces:     "全部接口",
		Localhost:         "本机",
		UnknownOwner:      "未知归属",
		Port:              "个端口",
		Ports:             "个端口",
		CopyPort:          "复制端口",
	},
	Kill: struct {
		Title           string
		Message         string
		Detail          string
		Confirm         string
		Force           string
		ForceDetail     string
		Cancel          string
		NotOwned        string
		Failed          string
		Succeeded       string
		NotRunning      string
		Unsupported     string
		GroupTitle      string
		GroupMessage    string
		GroupDetail     string
		ConfirmAll      string
		ConfirmAllShort string
		GroupEnded      string
		GroupRefused    string
		GroupFailed     string
	}{
		Title:           "结束该进程？",
		Message:         "%s（PID %d）将被要求退出。",
		Detail:          "该进程中未保存的工作可能丢失，此操作无法撤销。",
		Confirm:         "确认结束",
		Force:           "强制结束",
		ForceDetail:     "该进程未退出。强制结束可能损坏它的文件。",
		Cancel:          "取消",
		NotOwned:        "该进程属于其他用户。SysKit 只能结束你自己的进程。",
		Failed:          "无法结束该进程：%v",
		Succeeded:       "%s（PID %d）已退出。",
		NotRunning:      "%s（PID %d）已不在运行。",
		Unsupported:     "当前平台没有温和结束请求，结束该进程只能强制退出。",
		GroupTitle:      "结束这些进程？",
		GroupMessage:    "%s 共有 %d 个进程，它们都将被要求退出。",
		GroupDetail:     "其中任何未保存的工作都可能丢失，此操作无法撤销。",
		ConfirmAll:      "全部结束",
		ConfirmAllShort: "全部结束",
		GroupEnded:      "%s：已退出 %d 个进程",
		GroupRefused:    "另有 %d 个属于其他用户，未结束",
		GroupFailed:     "%d 个失败",
	},
	Settings: struct {
		Title          string
		Appearance     string
		Theme          string
		ThemeSystem    string
		ThemeLight     string
		ThemeDark      string
		Language       string
		LanguageHint   string
		LanguageSystem string
		Data           string
		Refresh        string
		RefreshHint    string
		RefreshOff     string
		Seconds        string
		About          string
		Version        string
		Platform       string
		Build          string
		ConfigPath     string
		Updates        string
		UpdatesHint    string
		CheckUpdates   string
		SaveFailed     string
		UnknownTab     string
	}{
		Title:          "设置",
		Appearance:     "外观",
		Theme:          "主题",
		ThemeSystem:    "跟随系统",
		ThemeLight:     "浅色",
		ThemeDark:      "深色",
		Language:       "语言",
		LanguageHint:   "立即生效，并会被记住。",
		LanguageSystem: "跟随系统",
		Data:           "数据",
		Refresh:        "自动刷新间隔",
		RefreshHint:    "默认每两秒一次；窗口隐藏或在后台时暂停采集。",
		RefreshOff:     "关闭",
		Seconds:        "%d 秒",
		About:          "关于",
		Version:        "版本",
		Platform:       "平台",
		Build:          "构建",
		ConfigPath:     "设置文件",
		Updates:        "更新",
		UpdatesHint:    "启动后不久检查一次新版本，之后每天一次。",
		CheckUpdates:   "检查更新",
		SaveFailed:     "设置无法保存：%v",
		UnknownTab:     "保存的页面 %q 不存在，已显示概览。",
	},
	ProcessState: struct {
		Running   string
		Sleeping  string
		Stopped   string
		Suspended string
		Zombie    string
		Idle      string
		Waiting   string
		Unknown   string
	}{
		Running:   "运行中",
		Sleeping:  "休眠",
		Stopped:   "已停止",
		Suspended: "已挂起",
		Zombie:    "僵尸",
		Idle:      "空闲",
		Waiting:   "等待",
		Unknown:   "未知",
	},
	Common: struct {
		Yes     string
		No      string
		OK      string
		Cancel  string
		Close   string
		Bytes   string
		Unknown string
	}{
		Yes:     "是",
		No:      "否",
		OK:      "确定",
		Cancel:  "取消",
		Close:   "关闭",
		Bytes:   "字节",
		Unknown: "未知",
	},
}
