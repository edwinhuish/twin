package sandbox

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/edwinhuish/twin/internal/inst"
	"github.com/edwinhuish/twin/internal/sysx"
)

// The hook runs on the host and before the mount-point work: it is allowed to
// create a path whose shape mount_pair then reads, and it must not run again
// when a launch is already inside this instance's own sandbox (that early exit
// is above this block in the rendered script).
func TestLauncherRunsEntrypointBeforeMounts(t *testing.T) {
	i := mountInstance()
	script := filepath.Join(t.TempDir(), "prep.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	i.Entrypoint = script
	p := inst.Paths{Home: "/home/edwin"}
	plan, err := Build(i, p, Runtime{Bwrap: "/usr/bin/bwrap"})
	if err != nil {
		t.Fatal(err)
	}
	body, err := RenderLauncher(i, p, plan)
	if err != nil {
		t.Fatal(err)
	}
	got := string(body)
	want := `TWIN_ID="$ID" TWIN_STATE="$STATE" TWIN_TARGET=/opt/wechat/wechat ` + script +
		` || twin_fail "$?" 启动前脚本失败：` + script + ` ` + script + "\n"
	if !strings.Contains(got, want) {
		t.Errorf("launcher is missing the entrypoint invocation %q:\n%s", want, got)
	}
	if ep, mp := strings.Index(got, want), strings.Index(got, "mount_point dir "); ep < 0 || mp < 0 || ep > mp {
		t.Errorf("entrypoint should run before the mount points (entrypoint at %d, mount at %d):\n%s", ep, mp, got)
	}
}

// level none has no re-entry guards and no mounts, but it still has a launcher
// and therefore still has the hook.
func TestLauncherRunsEntrypointWithoutASandbox(t *testing.T) {
	script := filepath.Join(t.TempDir(), "prep.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	i := passthroughInstance()
	i.Level = inst.LevelNone
	i.Root = ""
	i.Extras = nil
	i.Entrypoint = script
	p := inst.Paths{Home: "/home/edwin"}
	plan, err := Build(i, p, Runtime{})
	if err != nil {
		t.Fatal(err)
	}
	body, err := RenderLauncher(i, p, plan)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "启动前脚本失败："+script) {
		t.Errorf("level=none launcher is missing the entrypoint hook:\n%s", body)
	}
}

// A hook that cannot run is refused while the user is still looking at the
// instance, not only by a dialog after the next click.
func TestBuildRefusesAnUnrunnableEntrypoint(t *testing.T) {
	i := mountInstance()
	i.Entrypoint = filepath.Join(t.TempDir(), "missing.sh")
	if _, err := Build(i, inst.Paths{Home: "/home/edwin"}, Runtime{Bwrap: "/usr/bin/bwrap"}); err == nil {
		t.Error("Build accepted a missing entrypoint")
	}
}

// The launcher has to follow the user, not the machine the instance was
// generated on: everything under HOME must come out as "$HOME/...". The
// boundary matters — a sibling directory like /home/edwin2 is a different home.
func TestShHomeCollapsesHome(t *testing.T) {
	const home = "/home/edwin"
	cases := []struct{ in, want string }{
		{"/home/edwin", `"$HOME"`},
		{"/home/edwin/.xwechat", `"$HOME/.xwechat"`},
		{"/home/edwin/.local/state/twin/wechat2/xwechat", `"$HOME/.local/state/twin/wechat2/xwechat"`},
		{"/home/edwin2/x", `/home/edwin2/x`},
		{"/opt/wechat/wechat2", `/opt/wechat/wechat2`},
		{"/opt/wechat", `/opt/wechat`},
	}
	for _, c := range cases {
		if got := shHome(home, c.in); got != c.want {
			t.Errorf("shHome(%q) = %s, want %s", c.in, got, c.want)
		}
	}
}

func TestShHomeWithoutHomeLeavesTheTokenAlone(t *testing.T) {
	if got := shHome("", "/x/y"); got != `/x/y` {
		t.Errorf("shHome = %s", got)
	}
}

// A launcher nobody can read is a launcher nobody fixes: the quotes are for the
// tokens a shell would read as something else, and every other token is written
// the way it will be handed to bwrap.
//
// 引号是**双**的，而且 `$` 一个都不转义：定义里的 `$NAME` 就靠这一点在启动那一刻
// 展开（`/run/user/${UID}/gcr/ssh`、`SSH_AUTH_SOCK=$HOME/...`）。单引号会把字面量
// `${UID}` 交给 bwrap —— 那是"建了一个没人想建的目录"的来源。另外三个字符仍然要转
// 义：`"` 与 `\` 会提前结束引号，反引号会去执行命令。
func TestShQuotesOnlyWhatTheShellWouldReadDifferently(t *testing.T) {
	cases := []struct{ in, want string }{
		{"/usr/bin/bwrap", "/usr/bin/bwrap"},
		{"--dev-bind", "--dev-bind"},
		{"/", "/"},
		{"微信2", "微信2"},
		{"PATH=/a:/b", "PATH=/a:/b"},
		// The ones the quotes exist for: a space would split one argument into
		// two, and everything else here would be expanded or re-read.
		{"", `""`},
		{"/home/a b/x", `"/home/a b/x"`},
		{"it's", `"it's"`},
		{"$HOME/x", `"$HOME/x"`},
		{"a b", `"a b"`},
		{"{a,b}", `"{a,b}"`},
		{"*.png", `"*.png"`},
		{"x#y", `"x#y"`},
		// What still has to be escaped inside double quotes.
		{`/a"b`, `"/a\"b"`},
		{`/a\b`, `"/a\\b"`},
		{"/a`b", "\"/a\\`b\""},
	}
	for _, c := range cases {
		if got := Sh(c.in); got != c.want {
			t.Errorf("Sh(%q) = %s, want %s", c.in, got, c.want)
		}
	}
}

// A quote in a path must not break out of the surrounding double quotes.
func TestShHomeEscapesQuotes(t *testing.T) {
	if got := shHome("/h", `/h/.x"y`); got != `"$HOME/.x\"y"` {
		t.Errorf("shHome = %s", got)
	}
}

// ------------------------------------------------------------- mount points

func mountInstance() *inst.Instance {
	i := passthroughInstance()
	i.Binds = []inst.Bind{
		{Source: "~/.local/state/twin/wechat2/xwechat", Target: "~/.xwechat"},
		{Source: "~/Documents/xwechat_files", Target: "~/Documents/xwechat_files"},
		{Source: "/usr/share/wechat/theme.conf", Target: "~/.config/wechat/theme.conf", ReadOnly: true},
		{Source: "/etc/wechat/optional.conf", Target: "~/.config/wechat/optional.conf", ReadOnly: true, Try: true},
	}
	return i
}

// One line per mapping, both ends on it: the launcher has to be readable as the
// mapping list it is, and the in-place upgrade must render both ends equal
// rather than being special-cased away.
func TestLauncherRendersOneMountPairPerMapping(t *testing.T) {
	i := mountInstance()
	p := inst.Paths{Home: "/home/edwin"}
	plan, err := Build(i, p, Runtime{Bwrap: "/usr/bin/bwrap"})
	if err != nil {
		t.Fatal(err)
	}
	body, err := RenderLauncher(i, p, plan)
	if err != nil {
		t.Fatal(err)
	}
	got := string(body)

	for _, want := range []string{
		`mount_pair "$HOME/.local/state/twin/wechat2/xwechat" "$HOME/.xwechat" || twin_fail "$?" "建立挂载点失败：~/.local/state/twin/wechat2/xwechat → ~/.xwechat"` + "\n",
		`mount_pair "$HOME/Documents/xwechat_files" "$HOME/Documents/xwechat_files" || twin_fail "$?" "建立挂载点失败：~/Documents/xwechat_files → ~/Documents/xwechat_files"` + "\n",
		`mount_pair /usr/share/wechat/theme.conf "$HOME/.config/wechat/theme.conf" ro || twin_fail "$?"`,
		// The state root is a mount point like any other, and a file end needs
		// the helper that can create one. Its message keeps the quotes — it
		// says `~/…`, and a bare `~` at the start of a word expands — while the
		// mapping above lost them: quote a token only when it changes meaning
		// without them.
		`mount_point dir "$HOME/.local/state/twin/wechat2" || twin_fail "$?" "建立状态目录失败：~/.local/state/twin/wechat2"` + "\n",
		`touch -- "$2"`,
		// `:try` goes through the helper that does nothing when the source is
		// missing — bwrap skips that mount itself, so there is nothing to build
		// and nothing to complain about.
		`mount_try /etc/wechat/optional.conf "$HOME/.config/wechat/optional.conf" ro || twin_fail "$?"`,
		`[ -e "$1" ] || return 0`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("launcher is missing %q:\n%s", want, got)
		}
	}
	// The old shape: a bare `mkdir -p` on a mapping path. On a *file* that exits
	// non-zero, and `set -e` then kills the launcher before exec.
	if strings.Contains(got, "mkdir -p \"$HOME/.xwechat\"") {
		t.Errorf("launcher still mkdirs mapping ends directly:\n%s", got)
	}
	// `set -e` is suspended inside a function called as the left side of `||`,
	// so without this line the first mount_point's failure would be swallowed
	// by the second one's success — and bwrap would be the one to complain.
	if !strings.Contains(got, `mount_point "$kind" "$1" || return 1`) {
		t.Errorf("mount_pair does not pass on its first failure:\n%s", got)
	}
}

// The shape comes from the disk, and from whichever end is on it. Nothing there
// means directory: an empty file would claim the configuration is empty.
func TestMountKindFollowsTheEndOnDisk(t *testing.T) {
	home := t.TempDir()
	p := inst.Paths{Home: home}

	file := filepath.Join(home, "cfg")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, "d")
	if err := os.MkdirAll(filepath.Join(dir, "inner"), 0o755); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(home, "nowhere")

	cases := []struct {
		name string
		bind inst.Bind
		want string
	}{
		{"都不在 ⇒ 目录", inst.Bind{Source: missing + "/a", Target: missing + "/b"}, mountDir},
		{"目标端是文件 ⇒ 文件", inst.Bind{Source: missing + "/a", Target: file}, mountFile},
		{"源端是文件 ⇒ 文件", inst.Bind{Source: file, Target: missing + "/b"}, mountFile},
		{"两端都是目录 ⇒ 目录", inst.Bind{Source: dir, Target: dir}, mountDir},
	}
	for _, c := range cases {
		if got := mountKind(p, c.bind); got != c.want {
			t.Errorf("%s：mountKind = %q, want %q", c.name, got, c.want)
		}
	}
}

// install must not create a directory where the mapping is a file: the launcher
// never touches a path that already exists, so a wrong-shaped private copy made
// here would survive every later launch.
func TestEnsureMountPointsCreatesFilesForFileMappings(t *testing.T) {
	home := t.TempDir()
	p := inst.Paths{Home: home}
	real := filepath.Join(home, "vlcrc") // the program's own config file
	if err := os.WriteFile(real, []byte("[core]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	i := &inst.Instance{ID: "vlc2", Binds: []inst.Bind{
		{Source: "~/.local/state/twin/vlc2/vlcrc", Target: "~/" + filepath.Base(real)},
		{Source: "~/.local/state/twin/vlc2/data", Target: "~/data"},
		{Source: "~/elsewhere", Target: "~/elsewhere2", ReadOnly: true},
		{Source: "~/.local/state/twin/vlc2/optional", Target: "~/optional", Try: true},
	}}
	if err := EnsureMountPoints(i, p); err != nil {
		t.Fatal(err)
	}

	private := filepath.Join(p.StateDir("vlc2"), "vlcrc")
	st, err := os.Stat(private)
	if err != nil {
		t.Fatalf("私有侧没建出来：%v", err)
	}
	if st.IsDir() {
		t.Errorf("文件型映射的私有侧被建成了目录：%s", private)
	}
	if !sysx.IsRegularFile(private) {
		t.Errorf("文件型映射的私有侧不是普通文件：%s", private)
	}
	// The program's own file is left exactly as it was.
	if body, err := os.ReadFile(real); err != nil || string(body) != "[core]\n" {
		t.Errorf("碰了程序自己的配置文件：%q %v", body, err)
	}

	if st, err := os.Stat(filepath.Join(p.StateDir("vlc2"), "data")); err != nil || !st.IsDir() {
		t.Errorf("目录型映射的私有侧应当是目录：%v %v", st, err)
	}
	// A `:ro` source is somebody else's path: twin must not manufacture it.
	if sysx.Exists(filepath.Join(home, "elsewhere")) {
		t.Error("只读映射的源不该被创建")
	}
	// `:try` 的私有侧同样不建 —— 源不在正是这个后缀的全部内容，在这里替它补齐
	// 会把"这一次没有这条映射"变成一个从此每次都有的空挂载。
	if sysx.Exists(filepath.Join(p.StateDir("vlc2"), "optional")) {
		t.Error(":try 映射的源不该被创建")
	}
}

// ---------------------------------------------------------------- option list

func passthroughInstance(extra ...string) *inst.Instance {
	// A real instance carries the base `gen` wrote into it — the root in
	// `bwrap.root` and the rest as the option lines of bwrap.extras, in the
	// order they reach the command. twin adds none of it at launch, so an
	// instance without it is one bwrap would start with nothing mounted.
	lines := []string{"--proc /proc", "--tmpfs /dev/shm", "--bind /tmp /tmp", "--die-with-parent"}
	return &inst.Instance{
		ID:              "wechat2",
		Level:           inst.LevelAlias,
		BadgeStyle:      "corner",
		Target:          "/opt/wechat/wechat",
		DesktopOverride: "./wechat2.desktop",
		Root:            "dev",
		Extras:          append(lines, extra...),
	}
}

// The base twin writes into the definition: the root as one word in
// `bwrap.root` (`dev` — which *is* `--dev-bind / /`), and everything else as
// the option lines `Plan` interleaves into bwrap.extras.
//
// Both branches of the /tmp decision have to leave /tmp *writable*, because a
// read-only /tmp is what a read-only root quietly produced — Chromium reports it
// as "[process_singleton_posix.cc] Failed to create socket directory", a message
// about a socket from a program the user only just wrapped. Which branch it is
// has to be visible in the file, so both spellings are asserted here rather than
// left to a launch-time decision.
func TestBaseIsWrittenByNode(t *testing.T) {
	for _, c := range []struct {
		name        string
		privateTmp  bool
		wantHostTmp string
	}{
		{"私有 /tmp", true, ""},
		{"宿主 /tmp", false, "/tmp"},
	} {
		b := BaseFor(c.privateTmp)
		if b.Root != "dev" {
			t.Errorf("%s：root = %q，want dev（--dev-bind / /）", c.name, b.Root)
		}
		if got := strings.Join(b.Head, " "); got != "--proc /proc" {
			t.Errorf("%s：head = %q", c.name, got)
		}
		if len(b.Tmpfs) != 1 || b.Tmpfs[0] != "/dev/shm" {
			t.Errorf("%s：tmpfs = %v，want [/dev/shm]（私有 /tmp 那条是调用方自己列表里的一条）", c.name, b.Tmpfs)
		}
		if got := strings.Join(b.Tail, " "); got != "--die-with-parent" {
			t.Errorf("%s：tail = %q", c.name, got)
		}
		// The host's /tmp is the branch that has to be *written*: under a tmpfs
		// the caller's own list already carries /tmp, and what is owed is the
		// line that swaps it back — which is why it is a path here and a line in
		// extras after that list (see BaseFor).
		if b.HostTmp != c.wantHostTmp {
			t.Errorf("%s：hostTmp = %q，want %q", c.name, b.HostTmp, c.wantHostTmp)
		}
	}
}

// The root goes down before everything, and the definition's option lines come
// after every mount.
//
// That order is the whole reason Build emits the root on its own instead of
// taking it from wherever a mount happens to sit: bubblewrap applies mounts in
// order and the later one wins, so a root bound *after* the alias overlay puts
// the host's directory back over the copy the program is supposed to run from —
// hiding the alias path, and with it the program. The key exists so that this
// position is a fact about the mount rather than a rule about the file's order.
func TestBuildPutsTheRootBeforeEverything(t *testing.T) {
	i := passthroughInstance("--unshare-pid", "--setenv", "TWIN_FOO", "bar")
	i.Binds = []inst.Bind{{Source: "~/.local/state/twin/wechat2/xwechat", Target: "~/.xwechat"}}
	plan, err := Build(i, inst.Paths{Home: "/home/edwin"}, Runtime{Bwrap: "/usr/bin/bwrap"})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(plan.Groups[0], " "); got != "--dev-bind / /" {
		t.Fatalf("第一组应当是根挂载，得到 %q", got)
	}
	// The definition's option lines reach the command after every mount, in the
	// order the file writes them — one group per line, all of them.
	var rest []string
	for _, g := range plan.Groups[1:] {
		rest = append(rest, strings.Join(g, " "))
	}
	if joined, want := strings.Join(rest, "\n"), strings.Join(i.Extras, "\n"); !strings.Contains(joined, want) {
		t.Fatalf("定义里那份选项列表没有按原序出现在根挂载之后：\n%s\nwant %s", joined, want)
	}
	// Everything twin derives comes after the root, so a mapping can overrule a
	// base mount the way bwrap promises (the later mount wins) — and the root is
	// not repeated down there.
	for _, g := range plan.Groups[1:] {
		if len(g) == 0 {
			continue
		}
		if g[0] == "--dev-bind" {
			t.Fatalf("根挂载又被发了一遍，或者派生参数排在了它前面：%q", g)
		}
	}
	// The argv must carry the separator twin owns.
	argv := plan.Argv()
	if argv[len(argv)-2] != "--" {
		t.Fatalf("argv is missing the program separator: %q", argv)
	}
}

// 根挂载的三种写法都要发成对应的那条 bwrap 选项 —— `root` 的三个词就是 bind 的
// 三个模式，走的是同一份渲染（bindGroup），所以这里断言的是"一个词等于一条挂载"。
func TestBuildRendersEveryRootMode(t *testing.T) {
	for _, c := range []struct{ root, want string }{
		{"ro", "--ro-bind / /"},
		{"rw", "--bind / /"},
		{"dev", "--dev-bind / /"},
	} {
		i := passthroughInstance()
		i.Root = c.root
		plan, err := Build(i, inst.Paths{Home: "/home/edwin"}, Runtime{Bwrap: "/usr/bin/bwrap"})
		if err != nil {
			t.Fatalf("root=%s: %v", c.root, err)
		}
		if got := strings.Join(plan.Groups[0], " "); got != c.want {
			t.Errorf("root=%s：第一组 = %q，want %q", c.root, got, c.want)
		}
	}
	// 空值不是"默认那个"：没有根挂载的定义由 Check 拦下（bwrap 会在一个什么都没挂
	// 的命名空间里启动程序），这里只确认它不会自己长出一条来。
	i := passthroughInstance()
	i.Root = ""
	i.Extras = nil
	if _, err := Build(i, inst.Paths{Home: "/home/edwin"}, Runtime{Bwrap: "/usr/bin/bwrap"}); err == nil {
		t.Error("没有根挂载的定义必须被 Check 拦下，而不是由 Build 补一个")
	}
}

// 老定义把根挂载写在 bind 里（`/:/:dev`），Build 照旧认它 —— 而且在文件里排第几
// 都不影响它落在命令的第一位（新写法用 root 键，这一条只为不打断已装好的实例）。
func TestBuildStillReadsTheOldRootSpelling(t *testing.T) {
	i := passthroughInstance()
	i.Root = ""
	i.Binds = []inst.Bind{
		{Source: "~/.local/state/twin/wechat2/xwechat", Target: "~/.xwechat"},
		{Source: "/", Target: "/", Dev: true},
	}
	plan, err := Build(i, inst.Paths{Home: "/home/edwin"}, Runtime{Bwrap: "/usr/bin/bwrap"})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(plan.Groups[0], " "); got != "--dev-bind / /" {
		t.Fatalf("第一组应当是 bind 里那条根挂载，得到 %q", got)
	}
	seen := 0
	for _, g := range plan.Groups {
		if len(g) > 0 && g[0] == "--dev-bind" {
			seen++
		}
	}
	if seen != 1 {
		t.Errorf("根挂载发了 %d 次，want 1 次", seen)
	}
}

// Without a sandbox there is no bwrap to separate from, so no `--` either.
func TestBuildNoSeparatorWithoutBwrap(t *testing.T) {
	i := &inst.Instance{ID: "app2", Level: inst.LevelNone, Target: "/opt/app/app",
		DesktopOverride: "./app2.desktop"}
	plan, err := Build(i, inst.Paths{Home: "/home/edwin"}, Runtime{})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Bwrap != "" {
		t.Fatalf("level=none must not resolve bwrap: %q", plan.Bwrap)
	}
}

// wrap 只去掉改名这一步：沙箱照起，overlay 那三条一条都不发，程序仍是真实路径。
// 它是两个轴里"沙箱开、改名关"的那一格，所以这里既验证 bwrap 在，也验证 overlay 不在。
func TestBuildWrapSandboxesWithoutTheOverlay(t *testing.T) {
	i := passthroughInstance()
	i.Level = inst.LevelWrap
	plan, err := Build(i, inst.Paths{Home: "/home/edwin"}, Runtime{Bwrap: "/usr/bin/bwrap"})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Bwrap == "" {
		t.Fatal("level=wrap 必须走 bwrap")
	}
	if plan.Prog != i.Target {
		t.Errorf("Prog = %q，want 真实路径 %q（wrap 不改名）", plan.Prog, i.Target)
	}
	args := strings.Join(plan.Args(), " ")
	for _, banned := range []string{"--overlay-src", "--tmp-overlay", i.AliasPath()} {
		if strings.Contains(args, banned) {
			t.Errorf("wrap 的 bwrap 调用里不该出现 %q：%s", banned, args)
		}
	}
	if !strings.Contains(args, "--dev-bind / /") {
		t.Errorf("wrap 的基座（含根挂载）必须照发：%s", args)
	}
}

// Extra tmpfs lines are the definition's, and Build passes them through
// verbatim. /tmp is deliberately not among them: which /tmp this instance gets
// is a decision about the root the base binds, so it is written in the file
// where that decision is — twin adding one here would be exactly the invisible
// argument this design removed.
func TestBuildEmitsTheDefinitionsTmpfsButNeverInventsTmp(t *testing.T) {
	i := passthroughInstance()
	i.Extras = append(i.Extras, "--tmpfs /var/cache/wechat")
	plan, err := Build(i, inst.Paths{Home: "/home/edwin"}, Runtime{Bwrap: "/usr/bin/bwrap"})
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Join(plan.Args(), " ")
	if !strings.Contains(args, "--tmpfs /var/cache/wechat") {
		t.Errorf("argv 里没有定义里那条 tmpfs：%s", args)
	}
	if strings.Contains(args, "--tmpfs /tmp") {
		t.Errorf("Build 自己补了 /tmp 的 tmpfs —— 那一条只该来自定义：%s", args)
	}
}

// The mode is the reason a mapping is not just two paths: `:ro` hands over
// somebody else's data, `:dev` lets a directory of device nodes through, and
// the bare form is the private copy everything else is built from. `:try` is a
// suffix on whichever of them was picked, and it is the only spelling that
// survives a source which is not there yet.
func TestBuildMapsEachModeToItsFlag(t *testing.T) {
	i := passthroughInstance()
	i.Binds = []inst.Bind{
		{Source: "~/.local/state/twin/wechat2/xwechat", Target: "~/.xwechat"},
		{Source: "/usr/share/wechat/theme.conf", Target: "~/.config/wechat/theme.conf", ReadOnly: true},
		{Source: "/dev/dri", Target: "/dev/dri", Dev: true},
		{Source: "~/.config/wechat/pending.conf", Target: "~/pending.conf", ReadOnly: true, Try: true},
		{Source: "~/.local/state/twin/wechat2/cache", Target: "~/.cache/wechat", Try: true},
	}
	plan, err := Build(i, inst.Paths{Home: "/home/edwin"}, Runtime{Bwrap: "/usr/bin/bwrap"})
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Join(plan.Args(), " ")
	for _, want := range []string{
		"--bind /home/edwin/.local/state/twin/wechat2/xwechat /home/edwin/.xwechat",
		"--ro-bind /usr/share/wechat/theme.conf /home/edwin/.config/wechat/theme.conf",
		"--dev-bind /dev/dri /dev/dri",
		"--ro-bind-try /home/edwin/.config/wechat/pending.conf /home/edwin/pending.conf",
		"--bind-try /home/edwin/.local/state/twin/wechat2/cache /home/edwin/.cache/wechat",
	} {
		if !strings.Contains(args, want) {
			t.Errorf("argv 里没有 %q：%s", want, args)
		}
	}
}

// 顺序：根挂载（root 键，永远第一位）→ 别名 overlay → 其余映射按文件顺序 →
// bwrap.extras 那几行（行序即命令序）→ setenv 收在最后。--remount-ro 之所以能排在
// 最后，是因为它只作用在已经存在的挂载上；基座那条"把宿主 /tmp 换回来"的 --bind 也是
// 靠这个位置压过前面那条 --tmpfs /tmp。
func TestBuildEmitsTheOptionLinesInFileOrder(t *testing.T) {
	i := passthroughInstance()
	i.Extras = []string{"--proc /proc", "--tmpfs /var/cache/wechat", "--die-with-parent"}
	i.Env = []inst.EnvVar{{Key: "TWIN_FOO", Value: "bar"}}
	i.Binds = []inst.Bind{
		{Source: "~/.local/state/twin/wechat2/xwechat", Target: "~/.xwechat"},
	}
	plan, err := Build(i, inst.Paths{Home: "/home/edwin"}, Runtime{Bwrap: "/usr/bin/bwrap"})
	if err != nil {
		t.Fatal(err)
	}
	argv := strings.Join(plan.Args(), " ")
	// The paths are folded to absolute form on the way out; the relative order
	// is what this test is about.
	order := []string{
		"--dev-bind / /",
		"--overlay-src /opt/wechat",
		"--bind /home/edwin/.local/state/twin/wechat2/xwechat /home/edwin/.xwechat",
		"--proc /proc",
		"--tmpfs /var/cache/wechat",
		"--die-with-parent",
		"--setenv TWIN_FOO bar",
	}
	at := -1
	for _, want := range order {
		idx := strings.Index(argv, want)
		if idx < 0 {
			t.Fatalf("argv 里没有 %q：%s", want, argv)
		}
		if idx < at {
			t.Errorf("%q 排在它该在的位置之前：%s", want, argv)
		}
		at = idx
	}
}

// 留空就是"没要这个"，不能变成"要默认的那个"：默认的那几条写在定义里（root / bind /
// env / extras），是文件里看得见的一段文本，twin 只补一条它自己的 —— TWIN_INSTANCE。
// 那一条不是用户对实例的决定，而是这个沙箱说"我是哪个实例"（见 inst.Env）；
// /tmp 那条尤其不能再被凭空加回来。
func TestBuildAddsOnlyTheTwinInstanceMarkerOfItsOwn(t *testing.T) {
	i := passthroughInstance()
	i.Extras = nil
	i.Env = nil
	i.Binds = nil
	plan, err := Build(i, inst.Paths{Home: "/home/edwin"}, Runtime{Bwrap: "/usr/bin/bwrap"})
	if err != nil {
		t.Fatal(err)
	}
	argv := strings.Join(plan.Args(), " ")
	// The root is the definition's, so it is the whole command; twin's other
	// addition is the alias overlay (identity, not an option).
	for _, unwanted := range []string{"--proc", "--tmpfs", "--remount-ro", "--bind /tmp /tmp"} {
		if strings.Contains(argv, unwanted) {
			t.Errorf("定义里没有 %s，Build 不该自己补上：%s", unwanted, argv)
		}
	}
	setenv := 0
	for _, g := range plan.Groups {
		if len(g) == 0 || g[0] != "--setenv" {
			continue
		}
		setenv++
		if want := []string{"--setenv", "TWIN_INSTANCE", "wechat2"}; !reflect.DeepEqual(g, want) {
			t.Errorf("Build 自己补的 --setenv 只有这一条，得到 %q", g)
		}
	}
	if setenv != 1 {
		t.Errorf("定义里没有 env，Build 只该补 TWIN_INSTANCE 那条，得到 %d 条：%s", setenv, argv)
	}
}

// redirect is alias plus a rule file, so the namespace part must be identical:
// the rename is what leaves the alias path in mountinfo and argv[0], and that
// is the evidence the rule matches on.
func TestBuildRedirectRenamesLikeAlias(t *testing.T) {
	alias := passthroughInstance()
	redirected := passthroughInstance()
	redirected.Level = inst.LevelRedirect

	pa, err := Build(alias, inst.Paths{Home: "/home/edwin"}, Runtime{Bwrap: "/usr/bin/bwrap"})
	if err != nil {
		t.Fatal(err)
	}
	pr, err := Build(redirected, inst.Paths{Home: "/home/edwin"}, Runtime{Bwrap: "/usr/bin/bwrap"})
	if err != nil {
		t.Fatal(err)
	}
	if pa.Prog != pr.Prog {
		t.Errorf("redirect 的入口应与 alias 相同：%q vs %q", pa.Prog, pr.Prog)
	}
	if strings.Join(pa.Args(), " ") != strings.Join(pr.Args(), " ") {
		t.Error("redirect 与 alias 的 bwrap 参数应当逐字相同")
	}
}

func TestRenderLauncherCarriesTheOptionListAndSeparator(t *testing.T) {
	i := passthroughInstance("--unshare-pid")
	i.Binds = append(i.Binds, inst.Bind{Source: "~/.local/state/twin/wechat2/xwechat", Target: "~/.xwechat"})
	plan, err := Build(i, inst.Paths{Home: "/home/edwin"}, Runtime{Bwrap: "/usr/bin/bwrap"})
	if err != nil {
		t.Fatal(err)
	}
	body, err := RenderLauncher(i, inst.Paths{Home: "/home/edwin"}, plan)
	if err != nil {
		t.Fatal(err)
	}
	got := string(body)
	for _, want := range []string{"  --dev-bind / / \\\n", "--unshare-pid"} {
		if !strings.Contains(got, want) {
			t.Errorf("launcher dropped %s from the option list:\n%s", want, got)
		}
	}
	if !strings.Contains(got, "  -- \\\n") {
		t.Errorf("launcher is missing twin's own `--`:\n%s", got)
	}
	// A path under HOME in the passthrough still has to follow $HOME.
	if !strings.Contains(got, `"$HOME/.xwechat"`) {
		t.Errorf("launcher baked in the generation-time home:\n%s", got)
	}
}

// `source.args` 属于程序，不属于 bwrap：它排在程序路径之后、桌面环境给的 `"$@"`
// 之前（开关在操作数前面），而两种启动器形状都必须带上它 —— level=none 直接 exec
// 程序时少一份参数，等于换了个程序在跑，而文件里看不出任何区别。
//
// 它们进启动器时**不加引号**：那行字读起来就是它实际跑的样子，`$HOME` / `~` 留给
// 启动它的 shell 去展开。加一层引号会让 `$HOME` 原样交给程序，而 `$HOME` 也正是
// 这份定义唯一能跨机器表达"这个用户的家目录"的办法。
func TestProgramArgsFollowTheProgramInBothLauncherShapes(t *testing.T) {
	const home = "/home/edwin"
	i := passthroughInstance()
	i.Args = []string{"--ozone-platform=wayland", "--user-data-dir=$HOME/x"}
	p := inst.Paths{Home: home}
	plan, err := Build(i, p, Runtime{Bwrap: "/usr/bin/bwrap"})
	if err != nil {
		t.Fatal(err)
	}
	// The argv carries them in command order, and the caller's own arguments
	// (what `%U` expands to) stay last: an operand comes after the switches.
	// No expansion happens at build time — that is what keeps `$HOME` (and a
	// `~`) for the launching shell instead of freezing this machine's home.
	argv := plan.Argv("file:///x")
	want := []string{plan.Prog, "--ozone-platform=wayland", "--user-data-dir=$HOME/x", "file:///x"}
	if got := argv[len(argv)-len(want):]; !reflect.DeepEqual(got, want) {
		t.Errorf("argv 尾部 = %q，want %q", got, want)
	}
	// --dry-run prints plan.String(), so an argument missing from it would be
	// an argument the user never gets to see before it lands.
	if !strings.Contains(plan.String(), "--user-data-dir=$HOME/x") {
		t.Errorf("plan.String 里没有程序的参数（或给它加了引号）：\n%s", plan)
	}

	body, err := RenderLauncher(i, p, plan)
	if err != nil {
		t.Fatal(err)
	}
	if want := "  /opt/wechat/wechat2 --ozone-platform=wayland --user-data-dir=$HOME/x \"$@\" 2>&3"; !strings.Contains(string(body), want) {
		t.Errorf("启动器里的参数位置不对或被加了引号（want %q）：\n%s", want, body)
	}
	if strings.Contains(string(body), "'--ozone-platform=wayland'") ||
		strings.Contains(string(body), "'--user-data-dir=") {
		t.Errorf("source.args 不该被加引号 —— 那一行要能照字面读：\n%s", body)
	}

	// The same definition without a sandbox: no bwrap, same arguments.
	plain := &inst.Instance{ID: "app2", Level: inst.LevelNone, Target: "/opt/app/app",
		DesktopOverride: "./app2.desktop", Args: []string{"--foo bar"}}
	plainPlan, err := Build(plain, p, Runtime{})
	if err != nil {
		t.Fatal(err)
	}
	plainBody, err := RenderLauncher(plain, p, plainPlan)
	if err != nil {
		t.Fatal(err)
	}
	if want := "exec /opt/app/app --foo bar \"$@\" 2>&3"; !strings.Contains(string(plainBody), want) {
		t.Errorf("level=none 的启动器丢了 source.args（want %q）：\n%s", want, plainBody)
	}
}

// TWIN_INSTANCE is the sandbox's own mark, not a value the definition can
// choose: it names the instance a process is already inside, which is what the
// launcher's re-entry guard reads. It goes after bwrap.env, so an old
// definition that still carries the line cannot win over it.
func TestBuildEmitsTwinInstanceAfterTheDefinitionsEnv(t *testing.T) {
	i := passthroughInstance()
	i.Env = []inst.EnvVar{{Key: "TWIN_FOO", Value: "bar"}}
	plan, err := Build(i, inst.Paths{Home: "/home/edwin"}, Runtime{Bwrap: "/usr/bin/bwrap"})
	if err != nil {
		t.Fatal(err)
	}
	last := plan.Groups[len(plan.Groups)-1]
	if want := []string{"--setenv", "TWIN_INSTANCE", "wechat2"}; !reflect.DeepEqual(last, want) {
		t.Fatalf("最后一组应当是 twin 自己的 TWIN_INSTANCE，得到 %q", last)
	}
	found := false
	for _, g := range plan.Groups[:len(plan.Groups)-1] {
		if len(g) == 3 && g[0] == "--setenv" && g[1] == "TWIN_FOO" && g[2] == "bar" {
			found = true
		}
	}
	if !found {
		t.Fatalf("bwrap.env 里那条应在它之前：%q", plan.Groups)
	}
}

// A wrapped program that starts itself again (an integrated terminal running
// its own CLI, a shell alias pointing at this very launcher) is already inside
// the namespace, and asking bwrap to overlay that directory a second time is
// refused by the kernel — EINVAL, measured, and only when the alias mount is
// inside the overlaid directory. So the launcher execs the alias directly when
// both facts say "you are inside instance X": the variable Build set, and the
// alias path, which exists only inside that namespace.
func TestLauncherSkipsBwrapWhenAlreadyInsideItsOwnSandbox(t *testing.T) {
	i := passthroughInstance()
	p := inst.Paths{Home: "/home/edwin"}
	plan, err := Build(i, p, Runtime{Bwrap: "/usr/bin/bwrap"})
	if err != nil {
		t.Fatal(err)
	}
	body, err := RenderLauncher(i, p, plan)
	if err != nil {
		t.Fatal(err)
	}
	got := string(body)
	guard := "if [ \"${TWIN_INSTANCE:-}\" = wechat2 ] && [ -e /opt/wechat/wechat2 ]; then\n"
	if !strings.Contains(got, guard) {
		t.Fatalf("启动器里没有「已经在自己的沙箱里」的判断：\n%s", got)
	}
	if !strings.Contains(got, "exec /opt/wechat/wechat2 \"$@\" 2>&3") {
		t.Errorf("这条捷径没有直接 exec 别名：\n%s", got)
	}
	// Before the mount-point work, not after: inside the namespace every path
	// those lines would create is already there, and repeating them is exactly
	// what this check exists to skip.
	if strings.Index(got, guard) > strings.Index(got, "mount_point dir") {
		t.Errorf("判断排在了挂载点准备之后：\n%s", got)
	}

	// Without a sandbox there is no namespace to be inside of, so no guard and
	// no marker either.
	plain := &inst.Instance{ID: "app2", Level: inst.LevelNone, Target: "/opt/app/app",
		DesktopOverride: "./app2.desktop"}
	plainPlan, err := Build(plain, p, Runtime{})
	if err != nil {
		t.Fatal(err)
	}
	plainBody, err := RenderLauncher(plain, p, plainPlan)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(plainBody), "TWIN_INSTANCE") {
		t.Errorf("level=none 没有沙箱，不该出现这个判断：\n%s", plainBody)
	}
}

func TestLintBwrapAcceptsKnownTokens(t *testing.T) {
	if w := LintBwrap([]string{"--unshare-pid", "--setenv", "TWIN_FOO", "bar"}); len(w) != 0 {
		t.Errorf("unexpected lint warnings: %q", w)
	}
}

// A typo must be called out with the intended name, not silently forwarded —
// bwrap would fail at launch, which is the worst place to find out.
func TestLintBwrapSuggestsNearestForTypo(t *testing.T) {
	warns := LintBwrap([]string{"--unshere-pid"})
	if len(warns) != 1 {
		t.Fatalf("warnings = %q, want exactly one", warns)
	}
	if !strings.Contains(warns[0], "--unshare-pid") {
		t.Errorf("no nearest-match hint in %q", warns[0])
	}
}

func TestLintBwrapWarnsOnBindInPassthrough(t *testing.T) {
	warns := LintBwrap([]string{"--ro-bind", "/a", "/b"})
	joined := strings.Join(warns, "\n")
	if !strings.Contains(joined, "--ro-bind") {
		t.Errorf("the offending option is not named: %q", warns)
	}
	if !strings.Contains(joined, "bind") {
		t.Errorf("the warning does not point at the supported route: %q", warns)
	}
}

// ------------------------------------------------------------- 启动失败报告

// launchSandbox prepares the three things a launcher needs in a test: a scratch
// HOME, a PATH with a fake dialog on it, and the file that fake records into.
//
// The dialog is faked rather than mocked away because the thing under test *is*
// a dialog: what matters is the text someone could select and copy out of it,
// not that a window opened.
func launchSandbox(t *testing.T) (home, bin, out string) {
	t.Helper()
	home, bin = t.TempDir(), t.TempDir()
	out = filepath.Join(bin, "zenity.out")
	fake := "#!/bin/bash\n{ printf 'ARGS: %s\\n' \"$*\"; cat; } > \"$TWIN_TEST_DIALOG_OUT\"\n"
	if err := os.WriteFile(filepath.Join(bin, "zenity"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	return home, bin, out
}

// runLauncher renders a launcher and runs the file `install` would have
// written. Every stream is a pipe, which is the whole point: a desktop launch
// has no terminal either, so the dialog is the only channel left. The script
// path comes back because the report signs itself with it ($0).
func runLauncher(t *testing.T, i *inst.Instance, p inst.Paths, rt Runtime,
	home, bin, out string, display bool) (sysx.Result, string) {
	t.Helper()
	if sysx.Which("bash") == "" {
		t.Skip("没有 bash：这份启动器本来就以 bash 为宿主")
	}
	plan, err := Build(i, p, rt)
	if err != nil {
		t.Fatal(err)
	}
	body, err := RenderLauncher(i, p, plan)
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(t.TempDir(), "launch")
	if err := os.WriteFile(script, body, 0o755); err != nil {
		t.Fatal(err)
	}
	env := []string{
		"HOME=" + home,
		"PATH=" + bin + ":" + os.Getenv("PATH"),
		"TWIN_TEST_DIALOG_OUT=" + out,
	}
	if display {
		// A graphical session, and nothing else: no terminal anywhere near it.
		env = append(env, "DISPLAY=:0.0")
	}
	res, err := sysx.RunEnv(env, script)
	if err != nil {
		t.Fatalf("启动器跑不起来：%v", err)
	}
	return res, script
}

func readText(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// blockerInstance is a mapping whose source cannot be manufactured: its parent
// is a regular file, so mount_point's mkdir fails before exec — the failure
// mode that used to look like a click that did nothing.
func blockerInstance(t *testing.T, home string) *inst.Instance {
	t.Helper()
	blocker := filepath.Join(home, "blocker")
	if err := os.WriteFile(blocker, []byte("not a directory\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	i := passthroughInstance()
	i.Binds = []inst.Bind{{Source: blocker + "/sub", Target: "~/data"}}
	return i
}

// A graphical session has no terminal, so the failure has to open a window —
// and the text in it has to be selectable, because the only thing anyone does
// with it is paste it into a bug report.
func TestLauncherShowsTheFailureInAGuiSession(t *testing.T) {
	home, bin, out := launchSandbox(t)
	i := blockerInstance(t, home)
	p := inst.Paths{Home: home}
	res, script := runLauncher(t, i, p, Runtime{Bwrap: "/usr/bin/bwrap"}, home, bin, out, true)

	if res.Code != 1 {
		t.Fatalf("mount_point 失败应当以 mkdir 的退出码收场，得到 %d（stderr=%q）", res.Code, res.Stderr)
	}
	report := filepath.Join(home, ".local/state/twin/wechat2/launch-error.log")
	shown := readText(t, out)
	for _, want := range []string{
		"twin wechat2：启动失败（退出码 1）",
		"哪一步没成：建立挂载点失败：" + filepath.Join(home, "blocker", "sub") + " → ~/data",
		// The captured stderr is the "why": this is the line a user pastes.
		"mkdir:",
		// mkdir 那句话本身不一定带路径（本机是 uutils coreutils：只印
		// "mkdir: Permission denied"），于是"哪个目录"的答案只能由启动器补上 —— 它得
		// 一起进报告，否则弹窗里只有一句无从查起的 Permission denied。
		"建不出这个路径：" + filepath.Join(home, "blocker", "sub"),
		"启动器：" + script,
		"报告文件：" + report,
	} {
		if !strings.Contains(shown, want) {
			t.Errorf("弹窗里缺 %q：\n%s", want, shown)
		}
	}
	// One composition, two readers: the window got byte-for-byte what was
	// written down. The fake prefixes its own argv, hence dropping one line.
	_, body, _ := strings.Cut(shown, "\n")
	if body != strings.TrimSuffix(readText(t, report), "\n") {
		t.Errorf("弹窗正文与报告文件不一致：\n%q\n%q", body, readText(t, report))
	}
}

// exec failing is "the program never started", and it is the one step a failing
// command cannot report: a non-interactive shell exits on the spot when exec
// cannot run the command, whatever set -e says.
func TestLauncherReportsAProgramThatCannotRun(t *testing.T) {
	home, bin, out := launchSandbox(t)
	gone := filepath.Join(home, "gone", "wechat")
	i := &inst.Instance{ID: "wechat2", Level: inst.LevelNone, Target: gone,
		DesktopOverride: "./wechat2.desktop"}
	p := inst.Paths{Home: home}
	res, _ := runLauncher(t, i, p, Runtime{}, home, bin, out, true)

	if res.Code != 127 {
		t.Fatalf("exec 失败应当保持 127，得到 %d（stderr=%q）", res.Code, res.Stderr)
	}
	shown := readText(t, out)
	for _, want := range []string{
		"启动失败（退出码 127）",
		// twin_why reads the disk instead of guessing, which also proves the
		// path went through $HOME rather than being baked at generation time.
		"哪一步没成：无法启动程序：" + gone + "（这个文件不在了）",
	} {
		if !strings.Contains(shown, want) {
			t.Errorf("弹窗里缺 %q：\n%s", want, shown)
		}
	}
	// bash's own wording still lands on the real stderr — the journal keeps the
	//原文 for whoever goes looking afterwards.
	if !strings.Contains(res.Stderr, gone) {
		t.Errorf("真 stderr 上应当留着 bash 的说法：%q", res.Stderr)
	}
}

// A terminal launch must stay exactly as it was: the same error is already on
// screen, and a window on top of it would only cover it up.
func TestLauncherStaysQuietWithoutAGraphicalSession(t *testing.T) {
	home, bin, out := launchSandbox(t)
	i := blockerInstance(t, home)
	p := inst.Paths{Home: home}
	res, _ := runLauncher(t, i, p, Runtime{Bwrap: "/usr/bin/bwrap"}, home, bin, out, false)

	if res.Code != 1 {
		t.Fatalf("退出码应当仍是 mkdir 的，得到 %d", res.Code)
	}
	if sysx.Exists(out) {
		t.Error("没有图形会话时不该弹窗")
	}
	if sysx.Exists(filepath.Join(home, ".local/state/twin/wechat2/launch-error.log")) {
		t.Error("终端启动不该写报告文件")
	}
	if !strings.Contains(res.Stderr, "mkdir:") {
		t.Errorf("错误应当原样落在 stderr 上：%q", res.Stderr)
	}
}

// 失败在哪一个目录上，得由启动器自己说出来：mkdir 的说法在有些机器上完全不带路径
// （本机是 uutils coreutils，"mkdir: Permission denied" 里没有一个字提到它想建什么），
// 而终端里没有报告可以事后翻 —— 那一句就在用户眼前，这是唯一能补的地方。
//
// 两端的报法不一样，而且必须不一样：目录型的一端报的是它自己，文件型的一端报的是
// **父目录**（那才是 mkdir 建的东西）；把文件名贴上去会把读者送到一个既不存在、也不
// 可能被建出来的位置。
func TestLauncherNamesThePathItCouldNotCreate(t *testing.T) {
	for _, c := range []struct {
		name string
		bind func(home string) inst.Bind
		want func(home string) string
	}{
		{
			"目录端",
			func(home string) inst.Bind {
				return inst.Bind{Source: filepath.Join(home, "blocker", "sub"), Target: "~/data"}
			},
			func(home string) string { return filepath.Join(home, "blocker", "sub") },
		},
		{
			"文件端",
			func(home string) inst.Bind {
				return inst.Bind{
					Source: filepath.Join(home, "src.conf"),
					Target: filepath.Join(home, "blocker", "dst.conf"),
				}
			},
			func(home string) string { return filepath.Join(home, "blocker") },
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			home, bin, out := launchSandbox(t)
			// 源端是个真文件：文件型的映射就是这么认出来的（形态看磁盘，见 mountKind）。
			if err := os.WriteFile(filepath.Join(home, "src.conf"), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
			i := blockerInstance(t, home)
			i.Binds = []inst.Bind{c.bind(home)}
			p := inst.Paths{Home: home}
			res, _ := runLauncher(t, i, p, Runtime{Bwrap: "/usr/bin/bwrap"}, home, bin, out, false)

			if res.Code != 1 {
				t.Fatalf("退出码应当仍是 mkdir 的，得到 %d", res.Code)
			}
			want := "建不出这个路径：" + c.want(home)
			if !strings.Contains(res.Stderr, want) {
				t.Errorf("stderr 里没说清是哪个路径没建出来（want %q）：%q", want, res.Stderr)
			}
		})
	}
}

// The dialog chain is picked for selectable text: xmessage's body is a Label
// nothing can be copied out of, and a notification is no better. A launcher
// that grew one of them would pass every other test here and still show the
// user a window they cannot copy from.
func TestLauncherOnlyOffersCopyableDialogs(t *testing.T) {
	i := passthroughInstance()
	p := inst.Paths{Home: "/home/edwin"}
	plan, err := Build(i, p, Runtime{Bwrap: "/usr/bin/bwrap"})
	if err != nil {
		t.Fatal(err)
	}
	body, err := RenderLauncher(i, p, plan)
	if err != nil {
		t.Fatal(err)
	}
	// Comments name the rejected tools on purpose, so the assertions look at
	// the lines that actually run something.
	var code strings.Builder
	for _, line := range strings.Split(string(body), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "#") {
			code.WriteString(line + "\n")
		}
	}
	got := code.String()
	for _, want := range []string{
		`[ ! -t 0 ] && [ ! -t 2 ] && [ -n "${WAYLAND_DISPLAY:-}${DISPLAY:-}" ]`,
		"zenity --text-info",
		"--textbox /dev/stdin",
		"yad --text-info",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("启动器缺 %q：\n%s", want, got)
		}
	}
	for _, unwanted := range []string{"xmessage", "notify-send"} {
		if strings.Contains(got, unwanted) {
			t.Errorf("弹窗链里混进了复制不出来的 %s：\n%s", unwanted, got)
		}
	}
}

// 已经在自己沙箱里时，启动器直接 exec 别名 —— 那正是"点第二下会报 overlay EINVAL"的那个场景。
// bwrap 这里给一个不存在的路径：真被调用就会失败，所以这个测试通过就等于它一次都没被调用。
func TestLauncherInsideItsOwnSandboxSkipsBwrap(t *testing.T) {
	if sysx.Which("bash") == "" {
		t.Skip("没有 bash：这份启动器本来就以 bash 为宿主")
	}
	dir := t.TempDir()
	// 这个"程序"只把自己的参数写下来 —— 那是"参数与 $@ 都原样到了它手里"的证据。
	const body = "#!/bin/bash\nprintf '%s\\n' \"$@\" > \"$OUT\"\n"
	prog := filepath.Join(dir, "demo")
	if err := os.WriteFile(prog, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	// The alias twin would create inside the namespace (a ro-bind of the real
	// program). On the host it is only there in this test, which is the point:
	// the launcher's second fact is "the name I need already resolves".
	alias := filepath.Join(dir, "demo2")
	if err := os.WriteFile(alias, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	i := &inst.Instance{
		ID: "demo2", Level: inst.LevelAlias, Target: prog,
		DesktopOverride: filepath.Join(dir, "demo2.desktop"),
		Args:            []string{"--flag"},
		Root:            "dev",
		Extras:          []string{"--proc /proc", "--die-with-parent"},
	}
	p := inst.Paths{Home: filepath.Join(dir, "home")}
	plan, err := Build(i, p, Runtime{Bwrap: filepath.Join(dir, "no-such-bwrap")})
	if err != nil {
		t.Fatal(err)
	}
	body2, err := RenderLauncher(i, p, plan)
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(dir, "launch")
	if err := os.WriteFile(script, body2, 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "argv")
	res, err := sysx.RunEnv([]string{
		"HOME=" + p.Home,
		"PATH=" + os.Getenv("PATH"),
		"TWIN_INSTANCE=" + i.ID,
		"OUT=" + out,
	}, script, "positional")
	if err != nil {
		t.Fatalf("启动器跑不起来：%v", err)
	}
	if res.Code != 0 {
		t.Fatalf("已经在沙箱里时不该再起 bwrap（退出码 %d，stderr=%s）", res.Code, res.Stderr)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("程序没跑起来：%v", err)
	}
	if want := "--flag\npositional\n"; string(got) != want {
		t.Errorf("程序收到的参数 = %q，want %q", got, want)
	}
}

// wrap 没有别名可用作"已经在沙箱里"的第二条证据，所以它不设那道判断：TWIN_INSTANCE
// 等于自己的 id 时照样起 bwrap（重入就多一层，伪造的 export 则照常建沙箱 —— 两种读法
// 要的是同一件事）。于是宿主上导出 TWIN_INSTANCE（shell 配置里手滑写一行就够了）
// **不能**让沙箱被跳过，否则这一档就多了一个静默关掉隔离的开关。bwrap 给一个不存在的
// 路径：真被调用就会失败，于是"退出码非零且程序没跑起来"正是"沙箱没有被跳过"的证据。
func TestLauncherWrapDoesNotTrustAnExportedTwinInstance(t *testing.T) {
	if sysx.Which("bash") == "" {
		t.Skip("没有 bash：这份启动器本来就以 bash 为宿主")
	}
	dir := t.TempDir()
	mark := filepath.Join(dir, "ran")
	prog := filepath.Join(dir, "demo")
	const body = "#!/bin/bash\ntouch \"$MARK\"\n"
	if err := os.WriteFile(prog, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	i := &inst.Instance{
		ID: "demo2", Level: inst.LevelWrap, Target: prog,
		DesktopOverride: filepath.Join(dir, "demo2.desktop"),
		Root:            "dev",
		Extras:          []string{"--proc /proc", "--die-with-parent"},
	}
	p := inst.Paths{Home: filepath.Join(dir, "home")}
	plan, err := Build(i, p, Runtime{Bwrap: filepath.Join(dir, "no-such-bwrap")})
	if err != nil {
		t.Fatal(err)
	}
	scriptBody, err := RenderLauncher(i, p, plan)
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(dir, "launch")
	if err := os.WriteFile(script, scriptBody, 0o755); err != nil {
		t.Fatal(err)
	}
	res, err := sysx.RunEnv([]string{
		"HOME=" + p.Home,
		"PATH=" + os.Getenv("PATH"),
		"TWIN_INSTANCE=" + i.ID,
		"MARK=" + mark,
	}, script, "positional")
	if err != nil {
		t.Fatalf("启动器跑不起来：%v", err)
	}
	if res.Code == 0 {
		t.Fatalf("宿主上导出 TWIN_INSTANCE 不该让 wrap 跳过沙箱（stderr=%s）", res.Stderr)
	}
	if sysx.Exists(mark) {
		t.Error("程序被直接跑起来了 —— 沙箱被这一行 export 关掉了")
	}
}

// 在**别人的**沙箱里起这一份启动器：再起一层 bwrap 一定是错的那一层 —— 新沙箱的根就是父沙箱
// 的根，父实例的 overlay、私有 /tmp、私有数据目录都在里面，而这个实例自己的别名不在（别名只在
// 它自己的命名空间里存在）⇒ 程序从真实路径启动，窗口 app_id 退回原值，身份静默地丢了。逃出去
// 只能由外面做，所以这一趟交给宿主的 systemd 用户管理器重跑这一份启动器。用一份假的 systemd-run
// 取证：它收到的是 $0 与 "$@"、TWIN_INSTANCE 被显式置空，而 bwrap 一次都没被碰（给的是个不存在
// 的路径，真被调用就会失败）。
func TestLauncherHandsBackToTheHostFromAnotherSandbox(t *testing.T) {
	if sysx.Which("bash") == "" {
		t.Skip("没有 bash：这份启动器本来就以 bash 为宿主")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	handback := filepath.Join(dir, "handback-argv")
	fake := "#!/bin/bash\nprintf '%s\\n' \"$@\" > \"$HAND_BACK_OUT\"\n"
	if err := os.WriteFile(filepath.Join(bin, "systemd-run"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	progOut := filepath.Join(dir, "prog-argv")
	prog := filepath.Join(dir, "demo")
	const body = "#!/bin/bash\nprintf '%s\\n' \"$@\" > \"$PROG_OUT\"\n"
	if err := os.WriteFile(prog, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	i := &inst.Instance{
		ID: "demo2", Level: inst.LevelAlias, Target: prog,
		DesktopOverride: filepath.Join(dir, "demo2.desktop"),
		Root:            "dev",
		Extras:          []string{"--proc /proc", "--die-with-parent"},
	}
	p := inst.Paths{Home: filepath.Join(dir, "home")}
	plan, err := Build(i, p, Runtime{Bwrap: filepath.Join(dir, "no-such-bwrap")})
	if err != nil {
		t.Fatal(err)
	}
	scriptBody, err := RenderLauncher(i, p, plan)
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(dir, "launch")
	if err := os.WriteFile(script, scriptBody, 0o755); err != nil {
		t.Fatal(err)
	}
	res, err := sysx.RunEnv([]string{
		"HOME=" + p.Home,
		"PATH=" + bin + ":" + os.Getenv("PATH"),
		"TWIN_INSTANCE=other1",
		// 门路的那条判断：会话总线由环境指名（测试里当然是个假地址 —— 真的
		// systemd-run 已经被上面的假货顶掉了）。
		"DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent/bus",
		"HAND_BACK_OUT=" + handback,
		"PROG_OUT=" + progOut,
	}, script, "positional")
	if err != nil {
		t.Fatalf("启动器跑不起来：%v", err)
	}
	if res.Code != 0 {
		t.Fatalf("交回宿主这一步应当成功（退出码 %d，stderr=%s）", res.Code, res.Stderr)
	}
	// 这一层什么都不该跑：程序要由宿主那一次重跑去跑。
	if sysx.Exists(progOut) {
		t.Error("交回宿主之后，这一层不该自己把程序跑起来")
	}
	got := readText(t, handback)
	if strings.Contains(got, "--dev-bind") || strings.Contains(got, "--overlay-src") {
		t.Errorf("交回宿主的那一条不该自己带 bwrap 参数：\n%s", got)
	}
	lines := strings.Split(strings.TrimRight(got, "\n"), "\n")
	if len(lines) < 3 {
		t.Fatalf("systemd-run 收到的参数太少：%q", lines)
	}
	// 末尾两条是"重跑谁"与"带什么参数"：桌面环境给的 %U / %F 也必须原样过去。
	if last := lines[len(lines)-1]; last != "positional" {
		t.Errorf("参数没有原样交过去，末尾是 %q：\n%s", last, got)
	}
	if self := lines[len(lines)-2]; !strings.HasSuffix(self, "/launch") {
		t.Errorf("交回去的应当是这一份启动器自己的路径，得到 %q：\n%s", self, got)
	}
	if sep := lines[len(lines)-3]; sep != "--" {
		t.Errorf("bwrap 那个分隔位置应当站着 --，得到 %q：\n%s", sep, got)
	}
	for _, want := range []string{
		"--user\n",
		"--wait\n",
		"--pipe\n",
		// 循环的保险：带着 TWIN_INSTANCE 过去，宿主那一次会再交回一次，永远落不到沙箱。
		"--setenv=TWIN_INSTANCE=\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("交回宿主的参数里缺 %q：\n%s", want, got)
		}
	}
}

// 交不回去的时候不能静默退回嵌套 —— 那会起一个错层的沙箱，身份悄悄丢掉。说清楚这次来自哪个
// 实例、为什么交不回去、下一步是什么：退出码 3 与"还有一步要人做"是同一个意思。
func TestLauncherSaysWhatToDoWhenItCannotGetBackToTheHost(t *testing.T) {
	if sysx.Which("bash") == "" {
		t.Skip("没有 bash：这份启动器本来就以 bash 为宿主")
	}
	dir := t.TempDir()
	// PATH 指向一个空目录：那台"没有 systemd-run"的机器。启动器这一段只用内建命令，够跑。
	empty := filepath.Join(dir, "empty-path")
	if err := os.MkdirAll(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	i := &inst.Instance{
		ID: "demo2", Level: inst.LevelAlias, Target: filepath.Join(dir, "demo"),
		DesktopOverride: filepath.Join(dir, "demo2.desktop"),
		Root:            "dev",
		Extras:          []string{"--proc /proc", "--die-with-parent"},
	}
	p := inst.Paths{Home: filepath.Join(dir, "home")}
	plan, err := Build(i, p, Runtime{Bwrap: filepath.Join(dir, "no-such-bwrap")})
	if err != nil {
		t.Fatal(err)
	}
	scriptBody, err := RenderLauncher(i, p, plan)
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(dir, "launch")
	if err := os.WriteFile(script, scriptBody, 0o755); err != nil {
		t.Fatal(err)
	}
	// 终端那一支：没有显示，所以 GUI=0，twin_fail 只退出、不弹窗也不写报告。
	// 机器上根本没有 systemd-run。
	res, err := sysx.RunEnv([]string{
		"HOME=" + p.Home,
		"PATH=" + empty,
		"TWIN_INSTANCE=other1",
	}, script, "positional")
	if err != nil {
		t.Fatalf("启动器跑不起来：%v", err)
	}
	if res.Code != 3 {
		t.Fatalf("交不回宿主应当以退出码 3 收场（还有一步要人做），得到 %d（stderr=%q）", res.Code, res.Stderr)
	}
	for _, want := range []string{"other1", "systemd-run"} {
		if !strings.Contains(res.Stderr, want) {
			t.Errorf("stderr 里应当出现 %q（要能看出是哪一层、缺什么）：%q", want, res.Stderr)
		}
	}
	if sysx.Exists(filepath.Join(p.StateDir(i.ID), "launch-error.log")) {
		t.Error("终端启动不该写报告文件")
	}

	// 有 systemd-run，但沙箱把 /run/user 遮掉了（root 收紧成 ro 之后没补回来，或者
	// --tmpfs /run）：门路一条都不通，于是连试都不该试 —— 那句话得由这一层说。
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	called := filepath.Join(dir, "handback-argv")
	fake := "#!/bin/bash\nprintf '%s\\n' \"$@\" > \"$HAND_BACK_OUT\"\n"
	if err := os.WriteFile(filepath.Join(bin, "systemd-run"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	res, err = sysx.RunEnv([]string{
		"HOME=" + p.Home,
		"PATH=" + bin + ":" + os.Getenv("PATH"),
		"TWIN_INSTANCE=other1",
		"HAND_BACK_OUT=" + called,
	}, script, "positional")
	if err != nil {
		t.Fatalf("启动器跑不起来：%v", err)
	}
	if res.Code != 3 {
		t.Fatalf("够不着宿主时应当以退出码 3 收场，得到 %d（stderr=%q）", res.Code, res.Stderr)
	}
	if !strings.Contains(res.Stderr, "够不着宿主") {
		t.Errorf("stderr 里应当说清是够不着宿主：%q", res.Stderr)
	}
	if sysx.Exists(called) {
		t.Error("门路都不通时不该再调 systemd-run（那只会留下它的那句英文）")
	}
}

// twin never runs the launcher, so a syntax error in it would first surface at
// the one moment nobody is watching: a click.
func TestLauncherIsValidBash(t *testing.T) {
	if sysx.Which("bash") == "" {
		t.Skip("没有 bash：这份启动器本来就以 bash 为宿主")
	}
	home := t.TempDir()
	p := inst.Paths{Home: home}
	plain := &inst.Instance{ID: "app2", Level: inst.LevelNone, Target: "/opt/app/app",
		DesktopOverride: "./app2.desktop"}
	sandboxed := mountInstance()
	trampolined := mountInstance()
	trampolined.Binds = nil
	operandSelf := mountInstance()
	operandSelf.OperandBind = inst.OperandBindSelf
	operandParent := mountInstance()
	operandParent.OperandBind = inst.OperandBindParent

	cases := []struct {
		name string
		i    *inst.Instance
		rt   Runtime
	}{
		{"纯身份", plain, Runtime{}},
		{"沙箱", sandboxed, Runtime{Bwrap: "/usr/bin/bwrap"}},
		{"跳板", trampolined, Runtime{
			Bwrap: "/usr/bin/bwrap", Copy: p.BwrapCopy(),
			Trampoline: "/opt/electron/electron", TrampolineEnv: []string{"ELECTRON_RUN_AS_NODE=1"},
			Bootstrap: p.Bootstrap(),
		}},
		{"操作数 self", operandSelf, Runtime{Bwrap: "/usr/bin/bwrap"}},
		{"操作数 parent", operandParent, Runtime{Bwrap: "/usr/bin/bwrap"}},
	}
	for _, c := range cases {
		plan, err := Build(c.i, p, c.rt)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		body, err := RenderLauncher(c.i, p, plan)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		script := filepath.Join(t.TempDir(), "launch")
		if err := os.WriteFile(script, body, 0o755); err != nil {
			t.Fatal(err)
		}
		if res, err := sysx.Run("bash", "-n", script); err != nil || res.Code != 0 {
			t.Errorf("%s：bash -n 不认这份启动器：%v %s", c.name, err, res.Stderr)
		}
	}
}

// ------------------------------------------------------------ 本次启动的操作数

// fakeBwrap writes the argv it was called with, one argument per line, and exits
// successfully. The generated launcher execs a *path* for bubblewrap, so the
// fake is handed in as Runtime.Bwrap rather than put on PATH — which is also
// how a real instance names its private copy.
func fakeBwrap(t *testing.T, dir, out string) string {
	t.Helper()
	path := filepath.Join(dir, "bwrap")
	body := "#!/bin/bash\nprintf '%s\\n' \"$@\" > \"" + out + "\"\n"
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// runRenderedLauncher renders and runs a launcher for one instance with one
// caller operand, returning the argv the (fake) bubblewrap received.
func runRenderedLauncher(t *testing.T, i *inst.Instance, p inst.Paths, bwrap, script, argvFile, operand string) []string {
	t.Helper()
	plan, err := Build(i, p, Runtime{Bwrap: bwrap})
	if err != nil {
		t.Fatal(err)
	}
	body, err := RenderLauncher(i, p, plan)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(script, body, 0o755); err != nil {
		t.Fatal(err)
	}
	res, err := sysx.RunEnv([]string{
		"HOME=" + p.Home,
		"PATH=" + os.Getenv("PATH"),
	}, script, operand)
	if err != nil {
		t.Fatalf("启动器跑不起来：%v", err)
	}
	if res.Code != 0 {
		t.Fatalf("启动器退出码 %d，stderr=%q", res.Code, res.Stderr)
	}
	return strings.Split(strings.TrimRight(readText(t, argvFile), "\n"), "\n")
}

// 这一整段的判据只有三条：认得出路径、绑的是同一个路径两遍、程序收到的 "$@" 原样。
// 每条用例都真跑一遍生成的脚本（假 bwrap 记下 argv），因为这段代码只在启动那一刻
// 存在，任何"渲染时看一眼"的测试都会放过它的错。
func TestLauncherBindsTheCallersOperandPaths(t *testing.T) {
	if sysx.Which("bash") == "" {
		t.Skip("没有 bash：这份启动器本来就以 bash 为宿主")
	}
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	docs := filepath.Join(home, "docs")
	if err := os.MkdirAll(docs, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(docs, "report 1.md")
	if err := os.WriteFile(file, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	uri := "file://" + strings.ReplaceAll(file, " ", "%20")

	cases := []struct {
		name    string
		mode    string
		operand string
		want    []string
	}{
		{"file:// 解成路径", inst.OperandBindSelf, uri, []string{file}},
		{"普通绝对路径", inst.OperandBindSelf, file, []string{file}},
		{"parent 放宽到所在的目录", inst.OperandBindParent, file, []string{docs}},
		{"parent 遇到目录操作数仍是它自己", inst.OperandBindParent, docs, []string{docs}},
		{"URL 不是路径", inst.OperandBindSelf, "https://example.com/a", nil},
		{"根不是一个要打开的文件", inst.OperandBindSelf, "file:///", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			argvFile := filepath.Join(dir, "argv")
			i := passthroughInstance()
			i.Level = inst.LevelWrap // 没有 overlay：这条测试只看参数
			i.Binds = nil
			i.OperandBind = c.mode
			p := inst.Paths{Home: home}

			argv := runRenderedLauncher(t, i, p, fakeBwrap(t, dir, argvFile),
				filepath.Join(dir, "launch"), argvFile, c.operand)

			// 程序收到的还是原样的那个词：这一段只读 "$@"，不改写它。
			if last := argv[len(argv)-1]; last != c.operand {
				t.Errorf("程序收到的最后一个参数 = %q，want %q", last, c.operand)
			}
			var bound []string
			for n := 0; n < len(argv); n++ {
				if argv[n] != "--bind-try" {
					continue
				}
				if n+2 >= len(argv) || argv[n+1] != argv[n+2] {
					t.Fatalf("--bind-try 后面应当是同一条路径两遍：%q", argv[n:])
				}
				bound = append(bound, argv[n+1])
				n += 2
			}
			if !reflect.DeepEqual(bound, c.want) {
				t.Errorf("绑定 = %q，want %q\nargv: %q", bound, c.want, argv)
			}
		})
	}
}

// 关掉的时候一个字节都不该多：生成的脚本里连那段函数都不该有（死代码读起来
// 像"这里做过什么"，而它什么都没做），argv 里也不该出现那条挂载。
func TestLauncherLeavesOperandsAloneWhenOff(t *testing.T) {
	if sysx.Which("bash") == "" {
		t.Skip("没有 bash：这份启动器本来就以 bash 为宿主")
	}
	dir := t.TempDir()
	argvFile := filepath.Join(dir, "argv")
	i := passthroughInstance()
	i.Level = inst.LevelWrap
	i.Binds = nil
	p := inst.Paths{Home: t.TempDir()}
	script := filepath.Join(dir, "launch")
	bwrap := fakeBwrap(t, dir, argvFile)

	plan, err := Build(i, p, Runtime{Bwrap: bwrap})
	if err != nil {
		t.Fatal(err)
	}
	body, err := RenderLauncher(i, p, plan)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "twin_operand_args") {
		t.Errorf("operand_bind=off 的启动器里不该有那一段：\n%s", body)
	}
	if strings.Contains(plan.String(), "bwrap.operand_bind") {
		t.Errorf("预览也不该提这条规则：\n%s", plan.String())
	}

	argv := runRenderedLauncher(t, i, p, bwrap, script, argvFile, "/opt/some/file.txt")
	for _, a := range argv {
		if a == "--bind-try" {
			t.Errorf("off 时不该绑任何操作数：%q", argv)
		}
	}
}
