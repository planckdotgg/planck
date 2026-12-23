package ui

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
	"github.com/planckdotgg/planck/internal/ui/theme"
	"github.com/planckdotgg/planck/pkg/discovery"
)

func (a *App) generalPage(f *settingsFrame) {
	settingsHeader("General", "How this "+machineWord(a.goos)+" opens streams and what it shares with them.", nil)
	columns(1, 1, func() {
		setPanel("This device", nil, func() { a.entries(f, "general.name") })
		setPanel("Stream window", nil, func() { a.entries(f, "general.fullscreen", "general.metrics") })
	}, func() {
		setPanel("Shared clipboard", nil, func() { a.entries(f, "general.clipSend", "general.clipRecv") })
		setPanel("Privacy", nil, func() { a.entries(f, "general.telemetry") })
		setPanel("Diagnostics", nil, func() { a.entries(f, "general.inputTrace") })
	})
}

// sSwitch is a switch row of the client's settings field picks.
func (f *settingsFrame) sSwitch(title, help string, field func(*Settings) *bool) {
	f.switchRow(title, help, func() bool { s := f.s(); return *field(&s) },
		func(v bool) { f.setS(func(s *Settings) { *field(s) = v }) })
}

// hsSwitch is a switch row of the host's settings field picks.
func (f *settingsFrame) hsSwitch(title, help string, field func(*HostSettings) *bool) {
	f.switchRow(title, help, func() bool { hs := f.hs(); return *field(&hs) },
		func(v bool) { f.setHS(func(hs *HostSettings) { *field(hs) = v }) })
}

// gpSwitch is a switch row of the gamepad settings field picks.
func (f *settingsFrame) gpSwitch(title, help string, field func(*GamepadSettings) *bool) {
	f.switchRow(title, help, func() bool { gp := f.gp(); return *field(&gp) },
		func(v bool) { f.setGP(func(gp *GamepadSettings) { *field(gp) = v }) })
}

// clientNameRow names this device for the hosts it pairs with. The field
// edits a draft, saved on Enter or when the focus leaves.
func (a *App) clientNameRow(f *settingsFrame) {
	f.row("Device name", "What hosts list this device as when it pairs.", func() {
		a.drafts.field("Device name", func() string { a.tracks(); return a.backend.ClientName() }, a.machineName, 200, func(s string) {
			if name := strings.TrimSpace(s); name != a.backend.ClientName() {
				a.setSettingsErr(a.backend.SetClientName(name))
			}
		})
	})
}

// metricsRow picks what the in-stream metrics window shows as a stream
// starts: nothing, the compact readout, or the full window.
func (a *App) metricsRow(f *settingsFrame) {
	f.row("Metrics at stream start", "The overlay remembers where you left it. "+a.keyText(HotkeyCycleHUD)+" cycles it while streaming.", func() {
		sel := bound(func() int {
			switch l := f.layout(); {
			case l.Metrics && l.MetricsCompact:
				return 1
			case l.Metrics:
				return 2
			}
			return 0
		}, func(i int) {
			f.setLayout(func(l *OverlayLayout) { l.Metrics, l.MetricsCompact = i > 0, i == 1 })
		})
		segmented("Metrics at stream start", sel, "Off", "Compact", "Full")
	})
}

func (a *App) networkPage(f *settingsFrame) {
	settingsHeader("Network", "How this "+machineWord(a.goos)+" finds hosts and the route a stream takes.", nil)
	columns(1, 1, func() {
		setPanel("Tailscale", nil, func() { a.entries(f, "net.tailscale", "net.relay") })
		setPanel("Route", overriddenTag(f.e, false, knobRoute), func() { a.entries(f, "net.route") })
	}, func() {
		setPanel("LAN discovery", nil, func() { a.entries(f, "net.discovery") })
	})
}

func (a *App) tailscaleRow(f *settingsFrame) {
	ts := func() TailnetStatus { a.tracks(); return a.backend.Tailnet() }
	f.row("Tailscale", "Planck reads the local Tailscale client. Nothing else to install.", func() {
		statusPill(func() int {
			if ts().Running {
				return 3
			}
			return 0
		}, func() style.Color {
			if ts().Running {
				return theme.RoleDirect
			}
			return theme.RoleText3
		}, func() string {
			t := ts()
			if !t.Running {
				return "Not running"
			}
			if t.User != "" {
				return "Connected as " + t.User
			}
			return "Connected"
		})
	})
}

func statusPill[V mui.StringValue](bars func() int, col func() style.Color, text V) {
	mui.Row().Style(style.Height(28), style.PaddingX(theme.Space3), style.Gap(theme.Space2), style.Align(style.Center),
		style.Radius(theme.RadiusPill), style.BorderWidth(1), style.BorderColor(theme.RoleBorderStrong),
		style.Background(theme.RoleRaised)).Children(func() {
		sliceMeter(bars, 3, col)
		label(text).Style(style.SingleLine(true))
	})
}

func (a *App) relayRow(f *settingsFrame) {
	f.row("Relay bitrate cap", "Over a DERP relay the stream stays under this until a direct path opens.", func() {
		mui.Row().Style(style.Gap(theme.Space2), style.Align(style.Center)).Children(func() {
			sliceMeter(fixed(1), 3, fixed(theme.RoleRelay))
			hudReading(fmt.Sprint(derpCapMbps()), "Mbps")
		})
	})
}

func (a *App) routeRow(f *settingsFrame) {
	f.knobRow(knobRoute, "Route", knobRoute.desc+" For "+mui.Untrack(f.e.scope).name+"; pick a host under Video & Display.")
}

func (a *App) discoveryRow(f *settingsFrame) {
	f.switchRow("Answer LAN discovery while hosting", "Clients on this network find this "+machineWord(a.goos)+" without its address.",
		func() bool { return f.hs().Ports.Discovery != 0 },
		func(on bool) {
			f.setHS(func(hs *HostSettings) {
				hs.Ports.Discovery = 0
				if on {
					hs.Ports.Discovery = discovery.DefaultPort
				}
			})
		})
}

const (
	telemetryTitle = "Anonymous usage telemetry"
	telemetryHelp  = "Counts installs, launches and streams, with the codec and route type. Never names, addresses, screen content, audio, input or PINs."
)

const (
	inputTraceTitle = "Trace input and the cursor"
	inputTraceHelp  = "Writes every mouse move, click and cursor change here and on the host to JSON lines, for a bug report. The host follows this switch while it streams to this device."
)

// inputTraceRow is the input trace's switch, and where it writes, with a
// copy of the path.
func (a *App) inputTraceRow(f *settingsFrame) {
	f.sSwitch(inputTraceTitle, inputTraceHelp, func(s *Settings) *bool { return &s.InputTrace })
	st := func() InputTraceStatus { a.tracks(); return a.backend.InputTrace() }
	path := func() string { s := st(); return cmp.Or(s.File, s.Dir) }
	c := mui.Current()
	mui.Show(func() bool { return path() != "" }, func() {
		mui.Row().Style(style.Width(style.Fill), style.MinHeight(36), style.Align(style.Center), style.Gap(theme.Space3)).Children(func() {
			mono(path).Style(style.FontSize(theme.TextCaption), style.TextColor(theme.RoleText3), style.Shrink(1))
			mui.Spacer()
			button(buttonGhost, "Copy path", false).Style(style.Height(28)).OnClick(func() { c.WriteClipboard(mui.Untrack(path)) })
		})
		mui.Show(func() bool { return st().Err != "" }, func() {
			caption(func() string { return st().Err }).Style(style.TextColor(theme.RoleFault))
		})
	})
}

// settingEntries are every searchable setting, in each category's order.
var settingEntries = []settingEntry{
	{id: "general.name", cat: catGeneral, title: "Device name", help: "What hosts list this device as when it pairs.", aliases: "client name rename",
		build: (*App).clientNameRow},
	{id: "general.fullscreen", cat: catGeneral, title: "Open streams in full screen", aliases: "fullscreen window",
		build: func(a *App, f *settingsFrame) {
			f.sSwitch("Open streams in full screen", "Each stream opens in its own window. "+a.keyText(HotkeyFullscreen)+" switches full screen while streaming.", func(x *Settings) *bool { return &x.OpenFullscreen })
		}},
	{id: "general.metrics", cat: catGeneral, title: "Metrics at stream start", help: "The overlay remembers where you left it.", aliases: "hud overlay compact statistics",
		build: (*App).metricsRow},
	{id: "general.clipSend", cat: catGeneral, title: "Share this device’s clipboard", aliases: "clipboard copy paste send",
		build: func(a *App, f *settingsFrame) {
			f.sSwitch("Share this device’s clipboard", "Text and images up to 16 MiB go to the other end. Copies a password manager marks never do.", func(x *Settings) *bool { return &x.ClipboardSend })
		}},
	{id: "general.clipRecv", cat: catGeneral, title: "Accept the other end’s clipboard", aliases: "clipboard copy paste receive",
		build: func(a *App, f *settingsFrame) {
			f.sSwitch("Accept the other end’s clipboard", "", func(x *Settings) *bool { return &x.ClipboardReceive })
		}},
	{id: "general.telemetry", cat: catGeneral, title: telemetryTitle, help: telemetryHelp, aliases: "telemetry analytics privacy usage statistics tracking",
		build: func(a *App, f *settingsFrame) {
			f.sSwitch(telemetryTitle, telemetryHelp, func(x *Settings) *bool { return &x.UsageTelemetry })
		}},
	{id: "general.inputTrace", cat: catGeneral, title: inputTraceTitle, help: inputTraceHelp, aliases: "debug diagnostics trace log logs cursor mouse pointer bug report jsonl",
		build: (*App).inputTraceRow},

	{id: "host.name", cat: catHost, title: "Host name", help: "What other devices see this machine as.", aliases: "hostname rename",
		build: (*App).hostNameRow},
	{id: "host.display", cat: catHost, title: "Capture display", aliases: "monitor screen",
		build: (*App).captureDisplayRow},
	{id: "host.encoder", cat: catHost, title: "Encoder GPU", help: "Measured encode p50.", aliases: "gpu nvenc amf onevpl videotoolbox measure adapter",
		build: (*App).encoderRows},
	{id: "host.vddPrimary", cat: catHost, title: "Make the virtual display the primary one", aliases: "vdd virtual display primary",
		build: func(a *App, f *settingsFrame) {
			f.hsSwitch("Make the virtual display the primary one", "On a Windows host, games open on the session’s virtual display.", func(x *HostSettings) *bool { return &x.VDDPrimary })
		}},
	{id: "host.policy", cat: catHost, title: "Host policy", help: "What every client gets.", aliases: "policy forced codec resolution fps frame rate bitrate chroma 4:4:4 444 10-bit colour color",
		build: (*App).policyRows},
	{id: "host.ports", cat: catHost, title: "Ports", aliases: "port control media discovery udp firewall",
		build: (*App).portsRow},
	{id: "host.pinMode", cat: catHost, title: "Pairing code", help: "Rotating or fixed.", aliases: "pin code fixed rotating pair",
		build: (*App).pinModeRow},
	{id: "host.pinLAN", cat: catHost, title: "Require a code on the LAN", aliases: "pin code pair lan",
		build: func(a *App, f *settingsFrame) {
			f.hsSwitch("Require a code on the LAN", "A device on this network pairs only with the code.", func(x *HostSettings) *bool { return &x.RequirePINForLAN })
		}},
	{id: "host.tailnet", cat: catHost, title: "Trust my own Tailscale devices with no code", aliases: "pin code tailscale tailnet pair zero",
		build: func(a *App, f *settingsFrame) {
			f.hsSwitch("Trust my own Tailscale devices with no code", "Planck checks the Tailscale identity instead.", func(x *HostSettings) *bool { return &x.AllowTailscaleSameUser })
		}},
	{id: "host.stayAwake", cat: catHost, title: "Stay awake while hosting", aliases: "sleep power display awake caffeinate session",
		build: func(a *App, f *settingsFrame) {
			f.hsSwitch("Stay awake while hosting", "", func(x *HostSettings) *bool { return &x.StayAwake })
		}},
	{id: "host.lock", cat: catHost, title: "Lock this machine when the session ends", aliases: "lock screen mac pc computer session end disconnect privacy",
		build: func(a *App, f *settingsFrame) {
			f.hsSwitch("Lock this "+machineWord(a.goos)+" when the session ends", "", func(x *HostSettings) *bool { return &x.LockOnDisconnect })
		}},
	{id: "host.mute", cat: catHost, title: "Mute this computer’s speakers while streaming", aliases: "mute speakers sound audio silence",
		build: func(a *App, f *settingsFrame) {
			f.hsSwitch("Mute this computer’s speakers while streaming", "The stream still carries the sound.", func(x *HostSettings) *bool { return &x.MuteSpeakers })
		}},
	{id: "host.privacy", cat: catHost, title: "Privacy mode — blank the physical displays", aliases: "privacy blank displays screen off virtual display vdd",
		build: (*App).privacyRow},
	{id: "host.idle", cat: catHost, title: "Disconnect idle clients after", aliases: "idle timeout auto-disconnect minutes inactive afk",
		build: (*App).idleRow},
	{id: "host.kick", cat: catHost, title: "Connected client", help: "Kick the device streaming now.", aliases: "kick disconnect client boot",
		build: (*App).kickRow},
	{id: "host.paired", cat: catHost, title: "Paired devices", aliases: "revoke device fingerprint trusted clients",
		build: (*App).pairedTable},
	{id: "host.allowInput", cat: catHost, title: "Let clients control this machine", aliases: "input keyboard mouse gamepad permission",
		build: func(a *App, f *settingsFrame) {
			f.hsSwitch("Let clients control this machine", "Keyboard, mouse and gamepad from the device streaming.", func(x *HostSettings) *bool { return &x.AllowInput })
		}},
	{id: "host.fileTransfer", cat: catHost, title: "Allow incoming file transfers", aliases: "send files receive",
		build: func(a *App, f *settingsFrame) {
			f.hsSwitch("Allow incoming file transfers", "Turning off stops transfers. Clients may need to reconnect after you turn it on.", func(x *HostSettings) *bool { return &x.FileTransfer })
		}},
	{id: "host.clipboard", cat: catHost, title: "Clipboard when hosting", aliases: "clipboard copy paste direction",
		build: func(a *App, f *settingsFrame) {
			f.row("Clipboard when hosting", "", func() {
				pickFrom("Clipboard when hosting", clipboardValues, clipboardLabels,
					func() ClipboardDirection { return f.hs().Clipboard },
					func(v ClipboardDirection) { f.setHS(func(hs *HostSettings) { hs.Clipboard = v }) })
			})
		}},

	{id: "video.codec", cat: catVideo, title: "Codec", aliases: "hevc av1 h264 h.264 pyrowave encoder",
		build: (*App).codecRow},
	{id: "video.chroma", cat: catVideo, title: "Chroma", aliases: "4:4:4 444 4:2:0 420 colour color",
		build: func(a *App, f *settingsFrame) { f.knobRow(knobChroma, "Chroma", "") }},
	{id: "video.bitDepth", cat: catVideo, title: "Bit depth", aliases: "10-bit 8-bit banding hdr colour color",
		build: func(a *App, f *settingsFrame) { f.knobRow(knobBitDepth, "Bit depth", "") }},
	{id: "video.resolution", cat: catVideo, title: "Resolution", aliases: "size 1080p 1440p 4k 8k custom",
		build: (*App).resolutionRow},
	{id: "video.fps", cat: catVideo, title: "Frame rate", aliases: "fps hz refresh",
		build: func(a *App, f *settingsFrame) { f.knobRow(knobFPS, "Frame rate", "") }},
	{id: "video.bitrate", cat: catVideo, title: "Bitrate", aliases: "mbps bandwidth quality",
		build: (*App).bitrateRow},
	{id: "video.direct", cat: catVideo, title: "Direct to display (skip the compositor)", aliases: "compositor macos metal",
		build: func(a *App, f *settingsFrame) {
			f.knobRow(knobDirect, "Direct to display (skip the compositor)", "")
		}},
	{id: "video.vsync", cat: catVideo, title: "VSync — smoother, one frame slower", aliases: "tearing",
		build: func(a *App, f *settingsFrame) {
			f.knobRow(knobVSync, "VSync — smoother, one frame slower", "")
		}},
	{id: "video.hdr", cat: catVideo, title: "HDR10 output", aliases: "hdr hdr10 pq bt.2020 2020 edr",
		build: (*App).hdrRow},
	{id: "video.multi", cat: catVideo, title: "Open all host displays", aliases: "monitor multi-monitor displays every windows",
		build: (*App).multiDisplayRows},
	{id: "video.slices", cat: catVideo, title: "Sub-frame slices", aliases: "slice latency advanced",
		build: func(a *App, f *settingsFrame) {
			f.knobRow(knobSlices, "Sub-frame slices", "The first slice leaves the host sooner.")
		}},
	{id: "video.split", cat: catVideo, title: "NVENC two-engine split", aliases: "nvenc split advanced",
		build: func(a *App, f *settingsFrame) {
			f.knobRow(knobSplit, "NVENC two-engine split", "NVIDIA hosts with two engines, at 1440p and up.")
		}},
	{id: "video.vdd", cat: catVideo, title: "Ask the host for a virtual display", aliases: "vdd sudovda advanced",
		build: func(a *App, f *settingsFrame) {
			f.knobRow(knobVDD, "Ask the host for a virtual display", "Sized to this window, on the GPU that encodes.")
		}},
	{id: "video.vddGPU", cat: catVideo, title: "Virtual display GPU", aliases: "vdd gpu adapter advanced",
		build: (*App).gpuRow},
	{id: "video.presentation", cat: catVideo, title: "Scaling", help: "Decoder, constant frame rate.", aliases: "scaling fit fill decoder software constant",
		build: func(a *App, f *settingsFrame) { f.presentationRows() }},

	{id: "audio.stream", cat: catAudio, title: "Stream audio", aliases: "sound speakers",
		build: func(a *App, f *settingsFrame) {
			f.sSwitch("Stream audio", "Play the host’s sound on this device.", func(x *Settings) *bool { return &x.AudioEnabled })
		}},
	{id: "audio.volume", cat: catAudio, title: "Volume", aliases: "sound level",
		build: (*App).volumeRow},
	{id: "audio.mute", cat: catAudio, title: "Mute", aliases: "sound silence",
		build: func(a *App, f *settingsFrame) {
			f.sSwitch("Mute", "Silences the stream and keeps its audio running.", func(x *Settings) *bool { return &x.AudioMuted })
		}},
	{id: "audio.output", cat: catAudio, title: "Output device", aliases: "speakers headphones playback device sound",
		build: (*App).outputDeviceRow},
	{id: "audio.micDevice", cat: catAudio, title: "Microphone device", aliases: "mic input device headset",
		build: (*App).micDeviceRow},
	{id: "audio.hostCapture", cat: catAudio, title: "Capture device", help: "The sound this machine streams while hosting.", aliases: "host loopback wasapi screencapturekit system mix",
		build: (*App).hostCaptureRow},
	{id: "audio.virtualMic", cat: catAudio, title: "Virtual mic sink", help: "Where a client’s microphone plays while hosting.", aliases: "microphone host virtual cable vb-audio sink",
		build: (*App).virtualMicRow},
	{id: "audio.exclude", cat: catAudio, title: "Leave out apps", help: "Apps kept out of the sound while hosting.", aliases: "exclude app discord teams slack process mute host",
		build: (*App).excludeAppsRow},
	{id: "audio.mic", cat: catAudio, title: "Microphone", aliases: "mic voice",
		build: func(a *App, f *settingsFrame) {
			f.row("Microphone", "Every stream starts with it muted. Turn it on from the stream menu or with "+a.keyText(HotkeyMicrophone)+".", func() {})
		}},

	{id: "input.syskeys", cat: catInput, title: "Send system keys to the host", aliases: "immersive keyboard alt tab windows key",
		build: func(a *App, f *settingsFrame) {
			f.sSwitch("Send system keys to the host", "Immersive mode: Alt+Tab, the Windows key and "+a.hostKeysWord()+" shortcuts go to the stream.", func(x *Settings) *bool { return &x.SystemKeysCapture })
		}},
	{id: "input.mouse", cat: catInput, title: "Lock the mouse to the stream", aliases: "mouse cursor relative",
		build: func(a *App, f *settingsFrame) {
			f.sSwitch("Lock the mouse to the stream", "Relative motion, for games that turn the camera with the mouse.", func(x *Settings) *bool { return &x.RelativeMouse })
		}},
	{id: "input.swap", cat: catInput, title: "Swap ⌘ and Ctrl", aliases: "cmd command ctrl control swap mac windows modifier",
		build: (*App).swapRow},
	{id: "input.neverSend", cat: catInput, title: "Never send these keys", help: "Kept on this device even in immersive mode.", aliases: "blocklist pass-through passthrough push-to-talk local block chord keys",
		build: (*App).neverSendList},
	{id: "input.rules", cat: catInput, title: "What the capture field accepts", aliases: "chord rules modifier reserved conflict record",
		build: (*App).captureRules},
	{id: "input.hotkeys", cat: catInput, title: "Hotkeys", aliases: "shortcut chord keys stream menu hide overlay button metrics hud microphone full screen immersive cursor disconnect keyframe ctrl alt del display switch kick stop hosting reset",
		build: (*App).hotkeyTable},

	{id: "gamepad.controllers", cat: catGamepad, title: "Connected controllers", aliases: "controller gamepad joystick xbox dualsense dualshock bluetooth usb battery",
		build: (*App).controllerList},
	{id: "gamepad.preview", cat: catGamepad, title: "Live state", help: "Buttons, sticks and triggers as a stream sends them.", aliases: "preview test buttons sticks triggers test rumble vibration",
		build: (*App).livePreview},
	{id: "gamepad.mapping", cat: catGamepad, title: "Button mapping", aliases: "map unmap remap reset default sdl gamecontrollerdb copy paste mapping string",
		build: (*App).mappingRows},
	{id: "gamepad.leftDeadzone", cat: catGamepad, title: "Left stick deadzone", aliases: "deadzone dead zone drift stick calibration",
		build: func(a *App, f *settingsFrame) {
			f.percentRow("Left stick deadzone", "Radial: the stick still reaches full tilt.", func(g *GamepadSettings) *int { return &g.LeftDeadzone }, gamepadMaxDeadzone)
		}},
	{id: "gamepad.rightDeadzone", cat: catGamepad, title: "Right stick deadzone", aliases: "deadzone dead zone drift stick calibration",
		build: func(a *App, f *settingsFrame) {
			f.percentRow("Right stick deadzone", "", func(g *GamepadSettings) *int { return &g.RightDeadzone }, gamepadMaxDeadzone)
		}},
	{id: "gamepad.trigger", cat: catGamepad, title: "Trigger threshold", aliases: "trigger deadzone lt rt calibration",
		build: func(a *App, f *settingsFrame) {
			f.percentRow("Trigger threshold", "Travel ignored before a trigger counts.", func(g *GamepadSettings) *int { return &g.TriggerThreshold }, gamepadMaxTrigger)
		}},
	{id: "gamepad.invertLeft", cat: catGamepad, title: "Invert left stick Y", aliases: "invert y axis flip look",
		build: func(a *App, f *settingsFrame) {
			f.gpSwitch("Invert left stick Y", "", func(x *GamepadSettings) *bool { return &x.InvertLeftY })
		}},
	{id: "gamepad.invertRight", cat: catGamepad, title: "Invert right stick Y", aliases: "invert y axis flip look camera",
		build: func(a *App, f *settingsFrame) {
			f.gpSwitch("Invert right stick Y", "", func(x *GamepadSettings) *bool { return &x.InvertRightY })
		}},
	{id: "gamepad.rumble", cat: catGamepad, title: "Rumble", aliases: "vibration force feedback haptics",
		build: func(a *App, f *settingsFrame) {
			f.gpSwitch("Rumble", "Play a game’s rumble on this device’s controllers.", func(x *GamepadSettings) *bool { return &x.RumbleEnabled })
		}},
	{id: "gamepad.rumbleStrength", cat: catGamepad, title: "Rumble strength", aliases: "vibration intensity force feedback",
		build: func(a *App, f *settingsFrame) {
			mui.Show(func() bool { return f.gp().RumbleEnabled }, func() {
				f.percentRow("Rumble strength", "", func(g *GamepadSettings) *int { return &g.RumbleStrength }, gamepadMaxRumble)
			})
		}},
	{id: "gamepad.allowGuests", cat: catGamepad, title: "Allow guest gamepads", aliases: "host guest client controller permission",
		build: func(a *App, f *settingsFrame) {
			f.gpSwitch("Allow guest gamepads", "Controllers of the device streaming from this "+machineWord(a.goos)+" plug in as virtual ones.", func(x *GamepadSettings) *bool { return &x.AllowGuestGamepads })
		}},
	{id: "gamepad.virtualType", cat: catGamepad, title: "Virtual controller type", aliases: "xbox 360 dualshock ds4 dualsense ps4 ps5 emulate virtual controller",
		build: (*App).virtualTypeRow},
	{id: "gamepad.driver", cat: catGamepad, title: "Virtual gamepad driver", aliases: "vigembus vigem driver install driverkit",
		build: (*App).virtualPadStatusLine},
	{id: "gamepad.slots", cat: catGamepad, title: "Controller slots", aliases: "slot player order reorder reset move",
		build: (*App).slotRows},

	{id: "net.tailscale", cat: catNetwork, title: "Tailscale", aliases: "tailnet vpn",
		build: (*App).tailscaleRow},
	{id: "net.relay", cat: catNetwork, title: "Relay bitrate cap", aliases: "derp relay tailscale bitrate",
		build: (*App).relayRow},
	{id: "net.route", cat: catNetwork, title: "Route", aliases: "lan tailscale path preference",
		build: (*App).routeRow},
	{id: "net.discovery", cat: catNetwork, title: "Answer LAN discovery while hosting", aliases: "lan discovery find broadcast",
		build: (*App).discoveryRow},
}
