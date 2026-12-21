package components

// Module is implemented by any TUI/agent module that exposes settings.
type Module interface {
	Name() string
	Settings() []SettingItem
}

var registeredModules []Module

// RegisterModule registers a module so its settings are automatically exposed to TUI and HTTP.
func RegisterModule(m Module) {
	registeredModules = append(registeredModules, m)
}

// Manager coordinates reusable TUI module components.
type Manager struct {
	Settings *SettingsRegistry
}

// NewManager creates a new TUI module manager and collects settings from all registered modules.
func NewManager() *Manager {
	LoadExternalModules()
	reg := NewSettingsRegistry()
	for _, m := range registeredModules {
		reg.Register(m.Settings()...)
	}
	return &Manager{Settings: reg}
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

// FieldWithHint prompts for a single-line text field with a muted grey Tab-completable hint.
func (m *Manager) FieldWithHint(label, hint string) (string, bool) {
	return ReadFieldWithHint(label, hint)
}

// Markdown renders markdown text for the terminal.
func (m *Manager) Markdown(text string) string {
	return RenderMarkdown(text)
}

// MarkdownWidth renders markdown text wrapped to width.
func (m *Manager) MarkdownWidth(text string, width int) string {
	return RenderMarkdownWidth(text, width)
}

// MarkdownWidthThemed renders markdown wrapped to width in the given theme.
func (m *Manager) MarkdownWidthThemed(text string, width int, t Theme) string {
	return RenderMarkdownWidthThemed(text, width, t)
}

// MarkdownStream returns a buffered streaming markdown renderer.
func (m *Manager) MarkdownStream() *MarkdownStream {
	return NewMarkdownStream()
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

// Editor opens an external editor with initial text.
func (m *Manager) Editor(initial string) (string, error) {
	return OpenEditor(initial)
}
