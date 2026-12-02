package main

import "github.com/ebitengine/purego/objc"

// appPresentation is NSApp's presentation options. It asks for NSApp at
// each call: made before MyGo runs, it would make NSApp itself.
type appPresentation struct{}

func newPresentationSys() presentationSys { return appPresentation{} }

func nsApp() objc.ID {
	return objc.ID(objc.GetClass("NSApplication")).Send(objc.RegisterName("sharedApplication"))
}

func (appPresentation) options() uint {
	return objc.Send[uint](nsApp(), objc.RegisterName("presentationOptions"))
}

func (appPresentation) setOptions(o uint) {
	nsApp().Send(objc.RegisterName("setPresentationOptions:"), o)
}
