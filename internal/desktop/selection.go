package desktop

// Selection is kept by identity rather than by row index, so that a
// refresh, a sort or a filter does not move the detail panel to a
// different item. An empty identity means nothing is chosen.

// SelectProcess chooses the process with this identity, or none.
func (m *Model) SelectProcess(identity string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.selectedProcess = identity
}

// SelectedProcessIdentity returns the chosen process's identity, empty for
// none.
func (m *Model) SelectedProcessIdentity() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.selectedProcess
}

// SelectedProcess returns the chosen process, if it is among the rows the
// current search shows.
func (m *Model) SelectedProcess() (ProcessRow, bool) {
	identity := m.SelectedProcessIdentity()
	if identity == "" {
		return ProcessRow{}, false
	}
	for _, row := range m.ProcessRows() {
		if row.Identity == identity {
			return row, true
		}
	}
	return ProcessRow{}, false
}

// SelectPort chooses the port with this identity, or none.
func (m *Model) SelectPort(identity string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.selectedPort = identity
}

// SelectedPortIdentity returns the chosen port's identity.
func (m *Model) SelectedPortIdentity() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.selectedPort
}

// SelectedPort returns the chosen port, if the search still shows it.
func (m *Model) SelectedPort() (PortRow, bool) {
	identity := m.SelectedPortIdentity()
	if identity == "" {
		return PortRow{}, false
	}
	for _, row := range m.PortRows() {
		if row.Identity == identity {
			return row, true
		}
	}
	return PortRow{}, false
}

// SelectConnection chooses the connection with this identity, or none.
func (m *Model) SelectConnection(identity string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.selectedConnection = identity
}

// SelectedConnectionIdentity returns the chosen connection's identity.
func (m *Model) SelectedConnectionIdentity() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.selectedConnection
}

// SelectedConnection returns the chosen connection, if shown.
func (m *Model) SelectedConnection() (ConnectionRow, bool) {
	identity := m.SelectedConnectionIdentity()
	if identity == "" {
		return ConnectionRow{}, false
	}
	for _, row := range m.ConnectionRows() {
		if row.Identity == identity {
			return row, true
		}
	}
	return ConnectionRow{}, false
}

// SelectFile chooses the file owner with this identity, or none.
func (m *Model) SelectFile(identity string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.selectedFile = identity
}

// SelectedFileIdentity returns the chosen file owner's identity.
func (m *Model) SelectedFileIdentity() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.selectedFile
}

// SelectedFile returns the chosen file owner, if shown.
func (m *Model) SelectedFile() (FileRow, bool) {
	identity := m.SelectedFileIdentity()
	if identity == "" {
		return FileRow{}, false
	}
	for _, row := range m.FileRows() {
		if row.Identity == identity {
			return row, true
		}
	}
	return FileRow{}, false
}

// SelectHandle chooses the handle with this identity, or none.
func (m *Model) SelectHandle(identity string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.selectedHandle = identity
}

// SelectedHandleIdentity returns the chosen handle's identity.
func (m *Model) SelectedHandleIdentity() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.selectedHandle
}

// SelectedHandle returns the chosen handle, if shown.
func (m *Model) SelectedHandle() (HandleRow, bool) {
	identity := m.SelectedHandleIdentity()
	if identity == "" {
		return HandleRow{}, false
	}
	for _, row := range m.HandleRows() {
		if row.Identity == identity {
			return row, true
		}
	}
	return HandleRow{}, false
}

// Sorting. A header click sorts by its column, then reverses it, as the
// tables of every desktop do.

// SortProcesses sorts the process table by a column.
func (m *Model) SortProcesses(column string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.processSort = m.processSort.Toggle(column)
}

// ProcessSort returns the process table's order.
func (m *Model) ProcessSort() SortOrder {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.processOrder()
}

// processOrder is the table's order, defaulting to CPU descending: a
// process page is opened to find what is using the machine, and the
// heaviest CPU consumer is that answer.
//
// The stored order stays zero, so the first click on the CPU header
// reverses the default instead of asking for it again.
func (m *Model) processOrder() SortOrder {
	if m.processSort.Column == "" {
		return SortOrder{Column: "cpu", Descending: true}
	}
	return m.processSort
}

// SortPorts sorts the port table by a column.
func (m *Model) SortPorts(column string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.portSort = m.portSort.Toggle(column)
}

// PortSort returns the port table's order.
func (m *Model) PortSort() SortOrder {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.portSort
}

// SortFiles sorts the file table by a column.
func (m *Model) SortFiles(column string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.fileSort = m.fileSort.Toggle(column)
}

// FileSort returns the file table's order.
func (m *Model) FileSort() SortOrder {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.fileSort
}

// SortHandles sorts the handle table by a column.
func (m *Model) SortHandles(column string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.handleSort = m.handleSort.Toggle(column)
}

// HandleSort returns the handle table's order.
func (m *Model) HandleSort() SortOrder {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.handleSort
}
