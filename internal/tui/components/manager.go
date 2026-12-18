package components

// Manager coordinates reusable TUI module components.
type Manager struct{}

// NewManager creates a new TUI module manager.
func NewManager() *Manager {
	return &Manager{}
}

// PickOne opens a searchable single-select list.
func (m *Manager) PickOne(title string, items []string) int {
	return SinglePicker(title, items)
}

// PickMany opens a searchable multi-select checklist.
func (m *Manager) PickMany(title string, items []string, preselected map[string]bool) []string {
	return MultiPicker(title, items, preselected)
}

// Field prompts for a single-line text field (Esc cancels).
func (m *Manager) Field(label string) (string, bool) {
	return ReadField(label)
}

// Markdown renders markdown text for the terminal.
func (m *Manager) Markdown(text string) string {
	return RenderMarkdown(text)
}

// ToolCall formats a tool invocation line.
func (m *Manager) ToolCall(name string, args []byte, verbose bool) string {
	return FormatToolCall(name, args, verbose)
}

// ToolResult formats a tool result line.
func (m *Manager) ToolResult(name string, args []byte, result string, verbose bool) string {
	return FormatToolResult(name, args, result, verbose)
}

// Spinner returns a new braille spinner component.
func (m *Manager) Spinner() *Spinner {
	return NewSpinner()
}
