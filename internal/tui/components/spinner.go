package components

type spinnerModule struct{}

func (spinnerModule) Name() string { return "spinner" }
func (spinnerModule) Settings() []SettingItem {
	return []SettingItem{
		{Key: "spinner.enabled", Label: "Braille spinner", Category: "Appearance", Kind: SettingBool, Default: true},
	}
}

func init() { RegisterModule(spinnerModule{}) }
