package tray

// watchLinks does nothing on Windows: a link starts a second process, which
// hands its code to this one over the localhost server (localui.ShowRunning).
func watchLinks(func(string)) {}
