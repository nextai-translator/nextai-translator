package gui

// track sends a usage event, as the Tauri app's renderer did with
// trackEvent; nothing goes while collecting statistics is off.
func (a *App) track(name string, props map[string]any) {
	if a.Analytics != nil {
		a.Analytics.Track(name, props)
	}
}
