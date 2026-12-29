package app

// The AI agents page connects coding agents to the running desktop: the local
// automation endpoint, the MCP stdio server, and a terminal wrapper that sends
// an agent's commands through the capture proxy.

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/baba983/vscroxy/internal/brand"
	"github.com/baba983/vscroxy/internal/clientsetup"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/internal/update"
	"github.com/baba983/vscroxy/locales"
	"github.com/baba983/vscroxy/skills"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// agentsPanel is the page's own state. The two capability switches only shape
// the generated snippet; they are not settings and are never saved.
type agentsPanel struct {
	client         int
	allowWrite     bool
	fullAccess     bool
	allowSensitive bool
	// The helper lookups are cached so a drawing frame does not stat PATH
	// again; Check again repeats them.
	mcpPath    string
	mcpFound   bool
	mcpChecked bool
	cliPath    string
	cliFound   bool
	cliChecked bool
	// The installed skill is read once per page visit, client switch or
	// install action, never on every frame.
	skillChecked bool
	skillPath    string
	skill        agentSkillStatus
	// skillHome overrides the user home in tests; empty means os.UserHomeDir.
	skillHome string
	// The code blocks' Copy buttons show their check from these.
	mcpFlash   uikit.CopyFlash
	codexFlash uikit.CopyFlash
	cliFlash   uikit.CopyFlash
}

// mcpClientKind is one tab of the MCP client picker.
type mcpClientKind int

const (
	mcpClaudeCode mcpClientKind = iota
	mcpCodex
	mcpCursor
	mcpPi
	mcpOtherClient
)

type mcpServerConfig struct {
	Type    string   `json:"type,omitempty"`
	Command string   `json:"command"`
	Args    []string `json:"args"`
}

type mcpConfig struct {
	Servers map[string]mcpServerConfig `json:"mcpServers"`
}

func (a *app) agentsSettings() {
	uikit.SettingsCardPage(locales.AiAgents(), locales.AiAgentsHint(), func() {
		uikit.SettingsCard(locales.LocalAutomation(), func() {
			a.settingRow("general.localControl", locales.AllowAgentsToControl(), func() ui.Element {
				// The switch is the model's: it follows the endpoint's state,
				// and starting or stopping it writes back.
				on := ui.NewSignal(a.controlRunning())
				first := true
				ui.Watch(derive(func() bool { return a.controlRunning() }).Get, func(v, _ bool) {
					if first {
						first = false
					}
					on.Set(v)
				})
				ui.Watch(on.Get, func(v, prev bool) {
					if v != prev && v != a.controlRunning() {
						a.setLocalControl(v)
						changed()
					}
				})
				return uikit.SettingsSwitch(on, locales.AllowAgentsToControl())
			}, locales.AllowAgentsToControlHint())
			settingsCardRow(locales.ControlStatus(), func() ui.Element {
				return uikit.Meta(derive(func() string { return a.controlStatusText() }).Get).Style(s.SingleLine(true))
			}, "")
			ui.Show(derive(func() bool { return a.controlRunning() }), func() {
				uikit.SettingsCardBlock(locales.DiscoveryFile(), "", func() {
					uikit.Tip(uikit.Mono(shortenHome(a.controlPath)).Style(s.MaxLines(2)).Selectable(), a.controlPath)
				})
			})
		})
		a.agentsMCPSettings()
		a.agentsTerminalSettings()
		ui.Row().Children(func() {
			c := ui.Current()
			uikit.LinkButton(locales.LearnMore(), openIcon).OnClick(act(func() {
				c.OpenURL("https://github.com/" + update.Repository + "/blob/main/docs/automation.md#connect-an-ai-agent")
			}))
		})
	})
}

// controlStatusText says whether the endpoint is listening and when an agent
// last called it after authenticating.
func (a *app) controlStatusText() string {
	state := locales.ControlEndpointOff()
	if a.controlRunning() {
		state = locales.ControlEndpointOn()
	}
	return state + " · " + lastUsedText(a.controlLastUsed)
}

func lastUsedText(at time.Time) string {
	if at.IsZero() {
		return locales.NotUsedYet()
	}
	d := time.Since(at)
	switch {
	case d < time.Minute:
		return locales.LastUsedJustNow()
	case d < time.Hour:
		return locales.LastUsedMinutes(int(d.Minutes()))
	case d < 48*time.Hour:
		return locales.LastUsedHours(int(d.Hours()))
	}
	return locales.LastUsedDays(int(d.Hours() / 24))
}

// mcpExecutable and cliExecutable remember one lookup per page visit; Check
// again repeats it after someone builds or copies the binary.
func (a *app) mcpExecutable() (string, bool) {
	if !a.agents.mcpChecked {
		a.agents.mcpPath, a.agents.mcpFound = locateMCPBinary()
		a.agents.mcpChecked = true
	}
	return a.agents.mcpPath, a.agents.mcpFound
}

func (a *app) cliExecutable() (string, bool) {
	if !a.agents.cliChecked {
		a.agents.cliPath, a.agents.cliFound = locateCLIBinary()
		a.agents.cliChecked = true
	}
	return a.agents.cliPath, a.agents.cliFound
}

// executableKey is one helper binary's place: the card is made anew when a
// lookup finds it, or fails to.
type executableKey struct {
	path  string
	found bool
}

func (a *app) agentsMCPSettings() {
	uikit.SettingsCard(locales.McpServer(), func() {
		ui.DynamicOn(derive(func() executableKey {
			path, found := a.mcpExecutable()
			return executableKey{path: path, found: found}
		}).Get, func(key executableKey) {
			uikit.SettingsCardBlock(locales.McpExecutable(), "", func() {
				if key.found {
					uikit.Tip(uikit.Mono(key.path).Style(s.MaxLines(2)).Selectable(), key.path)
				} else {
					uikit.Hint(locales.McpExecutableMissing())
					uikit.CodeBlock("go build -o bin/"+brand.MCPName+" ./cmd/"+brand.MCPName, nil, nil)
				}
				if !key.found {
					ui.Row().Style(s.Gap(uikit.SpaceM)).Children(func() {
						uikit.LinkButton(locales.CheckAgain(), refreshIcon).OnClick(act(func() { a.agents.mcpChecked = false }))
						c := ui.Current()
						uikit.LinkButton(locales.DownloadRelease(), importIcon).OnClick(act(func() {
							c.OpenURL("https://github.com/" + update.Repository + "/releases")
						}))
					})
				}
			})
		})
		uikit.SettingsCardBlock(locales.McpClient(), "", func() {
			// Access first, then the client: the reader chooses what the
			// snippet may do before choosing where it goes.
			ui.Column().Style(s.Gap(uikit.SpaceXS)).Children(func() {
				uikit.Hint(locales.AgentSnippetRestartHint())
				allowWrite := bindField(&a.agents.allowWrite)
				ui.Watch(allowWrite.Get, func(v, _ bool) {
					if !v && a.agents.fullAccess {
						a.agents.fullAccess = false
						changed()
					}
				})
				uikit.Checkbox(allowWrite, locales.AllowChanges())
				uikit.Hint(locales.AllowChangesHint())
				ui.Show(observeValue(func() bool { return a.agents.allowWrite }), func() {
					uikit.Checkbox(bindField(&a.agents.fullAccess), locales.FullAccess())
					uikit.Hint(locales.FullAccessHint())
				})
				uikit.Checkbox(bindField(&a.agents.allowSensitive), locales.AllowRawAgentData())
				uikit.Hint(locales.AllowRawAgentDataHint())
				uikit.Hint(locales.AgentTextBodiesHint())
			})
			// The client and what the snippet may do decide the snippet:
			// another of either makes the picker and the code anew.
			type clientKey struct {
				client                                int
				allowWrite, fullAccess, fullSensitive bool
			}
			ui.DynamicOn(observeValue(func() clientKey {
				return clientKey{a.agents.client, a.agents.allowWrite, a.agents.fullAccess, a.agents.allowSensitive}
			}).Get, func(client clientKey) {
				labels := []string{locales.ClaudeCode(), locales.Codex(), locales.Cursor(), locales.Pi(), locales.OtherMcpClient()}
				selected := client.client
				if selected < 0 || selected >= len(labels) {
					selected = 0
				}
				chosen := ui.NewSignal(selected)
				ui.Watch(chosen.Get, func(v, prev int) {
					if v != prev && v != a.agents.client {
						a.agents.client = v
						a.resetAgentSkill()
						changed()
					}
				})
				uikit.Segmented(chosen, labels...).Label(locales.McpClient())
				path, found := a.mcpExecutable()
				snippetPath := path
				if !found {
					snippetPath = mcpPlaceholderPath(runtime.GOOS == "windows")
				}
				kind := mcpClientKind(client.client)
				snippet := mcpClientSnippet(kind, snippetPath, client.allowWrite, client.fullAccess, client.fullSensitive, runtime.GOOS == "windows")
				uikit.Hint(agentsSnippetHint(kind))
				c := ui.Current()
				uikit.CodeBlock(snippet, func() {
					c.WriteClipboard(snippet)
					a.done(locales.CopiedAgentSetup())
				}, &a.agents.mcpFlash)
				if kind == mcpCodex {
					toml := codexTomlSnippet(snippetPath, client.allowWrite, client.fullAccess, client.fullSensitive)
					uikit.Hint(locales.AgentCodexTomlHint())
					uikit.CodeBlock(toml, func() {
						c.WriteClipboard(toml)
						a.done(locales.CopiedAgentSetup())
					}, &a.agents.codexFlash)
				}
			})
		})
		a.agentSkillSettings()
	})
}

func agentsSnippetHint(kind mcpClientKind) string {
	switch kind {
	case mcpCursor:
		return locales.AgentCursorSnippetHint()
	case mcpPi:
		return locales.AgentPiSnippetHint()
	case mcpOtherClient:
		return locales.AgentOtherSnippetHint()
	}
	return locales.AgentCommandSnippetHint()
}

// agentSkillSettings installs the bundled skill for the selected client, or
// copies it when there is no confirmed user skills directory.
func (a *app) agentSkillSettings() {
	copySkill := func() {
		ui.Current().WriteClipboard(skills.Text())
		a.done(locales.AgentSkillCopied())
	}
	install := func() {
		// The file to write is the selected client's, as it is now.
		status, _ := a.currentAgentSkill()
		if err := installAgentSkill(status.path); err != nil {
			a.fail(locales.AgentSkill(), err)
			return
		}
		a.resetAgentSkill()
		a.done(locales.AgentSkillInstalledNotice())
	}
	// Installing, replacing or switching clients changes the row's card.
	key := func() agentSkillKey {
		st, ok := a.currentAgentSkill()
		return agentSkillKey{status: st.path + "\x00" + strconv.Itoa(int(st.state)), installable: ok}
	}
	ui.DynamicOn(derive(key).Get, func(k agentSkillKey) {
		status, installable := a.currentAgentSkill()
		if !installable {
			uikit.SettingsCardRow(locales.AgentSkill(), "", func() {
				uikit.SecondaryButton(locales.Copy(), copyIcon).OnClick(act(copySkill))
			})
			return
		}
		switch status.state {
		case skillMissing:
			uikit.SettingsCardRow(locales.AgentSkill(), "", func() {
				uikit.SecondaryButton(locales.AgentSkillInstall(), importIcon).OnClick(act(install))
			})
		case skillCurrent:
			uikit.SettingsCardRow(locales.AgentSkill(), locales.AgentSkillInstalled(shortenHome(status.path)), func() {
				uikit.LinkButton(locales.Copy(), copyIcon).OnClick(act(copySkill))
			})
		case skillOlder:
			uikit.SettingsCardRow(locales.AgentSkill(), locales.AgentSkillOlder(), func() {
				uikit.SecondaryButton(locales.AgentSkillUpdate(), refreshIcon).OnClick(act(install))
			})
		case skillModified:
			uikit.SettingsCardRow(locales.AgentSkill(), locales.AgentSkillModified(), func() {
				uikit.SecondaryButton(locales.AgentSkillReplace(), refreshIcon).OnClick(act(install))
			})
		default:
			uikit.SettingsCardRow(locales.AgentSkill(), locales.AgentSkillUnreadable(), func() {
				uikit.LinkButton(locales.Copy(), copyIcon).OnClick(act(copySkill))
			})
		}
	})
}

// agentSkillKey is the skill row's state, as text, so the row is made anew
// when the file or the client changes.
type agentSkillKey struct {
	status      string
	installable bool
}

func (a *app) agentsTerminalSettings() {
	windows := runtime.GOOS == "windows"
	uikit.SettingsCard(locales.CaptureAgentCommands(), func() {
		ui.DynamicOn(derive(func() executableKey {
			path, found := a.cliExecutable()
			return executableKey{path: path, found: found}
		}).Get, func(key executableKey) {
			uikit.SettingsCardBlock("", locales.CaptureAgentCommandsHint(), func() {
				path := key.path
				if !key.found {
					uikit.Hint(locales.CliExecutableMissing())
					uikit.CodeBlock("go build -o bin/"+brand.CLIName+" ./cmd/"+brand.CLIName, nil, nil)
					ui.Row().Style(s.Gap(uikit.SpaceM)).Children(func() {
						uikit.LinkButton(locales.CheckAgain(), refreshIcon).OnClick(act(func() { a.agents.cliChecked = false }))
						c := ui.Current()
						uikit.LinkButton(locales.DownloadRelease(), importIcon).OnClick(act(func() {
							c.OpenURL("https://github.com/" + update.Repository + "/releases")
						}))
					})
					path = cliPlaceholderPath(windows)
				}
				commands := cliCommands(path, windows)
				uikit.Hint(locales.CaptureAgentCommandsShellHint())
				c := ui.Current()
				uikit.CodeBlock(commands, func() {
					c.WriteClipboard(commands)
					a.done(locales.CopiedAgentSetup())
				}, &a.agents.cliFlash)
			})
		})
	})
}

// mcpClientSnippet renders the client's own registration form. shell paths are
// quoted for the platform's shell and JSON is escaped by the encoder; windows
// selects the command line syntax, not the JSON escaping. It is pure so the
// tests cover every flag combination on both platforms.
func mcpClientSnippet(client mcpClientKind, path string, allowWrite, fullAccess, allowSensitive, windows bool) string {
	flags := mcpWriteFlags(allowWrite, fullAccess, allowSensitive)
	quote := clientsetup.POSIXQuote
	if windows {
		quote = clientsetup.WindowsQuote
	}
	command := quote(path)
	if len(flags) > 0 {
		command += " " + strings.Join(flags, " ")
	}
	switch client {
	case mcpClaudeCode:
		return "claude mcp add " + brand.Name + " --transport stdio --scope user --" + " " + command
	case mcpCodex:
		return "codex mcp add " + brand.Name + " --" + " " + command
	case mcpPi:
		return "pi mcp add " + brand.Name + " --" + " " + command
	}
	server := mcpServerConfig{Command: path, Args: flags}
	if client == mcpCursor {
		server.Type = "stdio"
	}
	data, err := json.Marshal(mcpConfig{Servers: map[string]mcpServerConfig{brand.Name: server}})
	if err != nil {
		return "{}"
	}
	value := jsontext.Value(data)
	if err := value.Indent(jsontext.WithIndent("  ")); err == nil {
		return string(value)
	}
	return string(data)
}

// mcpWriteFlags is the one place the snippet turns the two switches into
// startup arguments. Plain --allow-write means all for compatibility, but the
// UI asks for an explicit tier so the copied command says what it grants.
func mcpWriteFlags(allowWrite, fullAccess, allowSensitive bool) []string {
	var flags []string
	if allowWrite {
		if fullAccess {
			flags = append(flags, "--allow-write=all")
		} else {
			flags = append(flags, "--allow-write=flows")
		}
	}
	if allowSensitive {
		flags = append(flags, "--allow-sensitive")
	}
	return flags
}

// codexTomlSnippet is the config.toml alternative to `codex mcp add`, which
// the Codex CLI and IDE extension share.
func codexTomlSnippet(path string, allowWrite, fullAccess, allowSensitive bool) string {
	flags := mcpWriteFlags(allowWrite, fullAccess, allowSensitive)
	quoted := make([]string, len(flags))
	for i, flag := range flags {
		quoted[i] = strconv.Quote(flag)
	}
	return "[mcp_servers." + brand.Name + "]\ncommand = " + strconv.Quote(path) + "\nargs = [" + strings.Join(quoted, ", ") + "]"
}

func mcpPlaceholderPath(windows bool) string {
	return helperPlaceholderPath(brand.MCPName, windows)
}

func cliPlaceholderPath(windows bool) string {
	return helperPlaceholderPath(brand.CLIName, windows)
}

func helperPlaceholderPath(name string, windows bool) string {
	if windows {
		return `C:\path\to\` + name + `.exe`
	}
	return "/path/to/" + name
}

// cliCommands is the terminal block's two commands with the CLI's own quoted
// path. POSIX uses sh/zsh's eval; Windows uses PowerShell, where stdout is
// piped to Invoke-Expression.
func cliCommands(path string, windows bool) string {
	if windows {
		quoted := clientsetup.WindowsQuote(path)
		return "& " + quoted + " env --shell powershell | Invoke-Expression\n" +
			"& " + quoted + " exec -- npm test"
	}
	quoted := clientsetup.POSIXQuote(path)
	return "eval \"$(" + quoted + " env)\"\n" + quoted + " exec -- npm test"
}

// locateMCPBinary and locateCLIBinary look beside the running executable, in
// the macOS bundle's Resources (where MyGo packages helpers), and on PATH.
func locateMCPBinary() (string, bool) {
	return locateHelperBinary(runtime.GOOS, mcpExecutableName(runtime.GOOS))
}

func locateCLIBinary() (string, bool) {
	return locateHelperBinary(runtime.GOOS, cliExecutableName(runtime.GOOS))
}

func locateHelperBinary(goos, name string) (string, bool) {
	var exe, resources string
	if path, err := os.Executable(); err == nil {
		if real, err := filepath.EvalSymlinks(path); err == nil {
			path = real
		}
		exe = path
	}
	if dir, err := mygo.App.Path(mygo.PathResources); err == nil {
		resources = dir
	}
	for _, candidate := range helperBinaryCandidates(exe, resources, goos, name) {
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() &&
			(goos == "windows" || info.Mode().Perm()&0o111 != 0) {
			return candidate, true
		}
	}
	if path, err := exec.LookPath(name); err == nil {
		if absolute, err := filepath.Abs(path); err == nil {
			path = absolute
		}
		return path, true
	}
	return "", false
}

func mcpExecutableName(goos string) string {
	return helperExecutableName(brand.MCPName, goos)
}

func cliExecutableName(goos string) string {
	return helperExecutableName(brand.CLIName, goos)
}

func helperExecutableName(name, goos string) string {
	if goos == "windows" {
		return name + ".exe"
	}
	return name
}

// mcpBinaryCandidates lists the places an app package puts a helper. The
// macOS bundle keeps its executable in Contents/MacOS and resources in
// Contents/Resources; elsewhere MyGo puts resources beside the executable.
func mcpBinaryCandidates(exe, resources, goos string) []string {
	return helperBinaryCandidates(exe, resources, goos, mcpExecutableName(goos))
}

func helperBinaryCandidates(exe, resources, goos, name string) []string {
	var candidates []string
	add := func(path string) {
		if path == "" {
			return
		}
		path = filepath.Clean(path)
		if slices.Contains(candidates, path) {
			return
		}
		candidates = append(candidates, path)
	}
	if exe != "" {
		dir := filepath.Dir(exe)
		add(filepath.Join(dir, name))
		if goos == "darwin" && filepath.Base(dir) == "MacOS" && filepath.Base(filepath.Dir(dir)) == "Contents" {
			contents := filepath.Dir(dir)
			add(filepath.Join(contents, "Resources", name))
			add(filepath.Join(contents, "Resources", "bin", name))
		}
	}
	if resources != "" {
		add(filepath.Join(resources, name))
		add(filepath.Join(resources, "bin", name))
	}
	return candidates
}
