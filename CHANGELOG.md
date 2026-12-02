# 变更日志

本文件记录本项目的显著变更，格式参考 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/)，
版本号遵循[语义化版本](https://semver.org/lang/zh-CN/)。

> 本仓库之前的开发历史没有版本控制记录，所以本文件从下一次提交开始记。
> 当前开发中的版本是 `0.2.0-dev`（见 `cmd/twin/main.go` 的 `version` 默认值）。

## [Unreleased]

### Added

- **`entrypoint`：启动前脚本**。定义里的一个路径（`twin gen --entrypoint <脚本>` 也写它），启动器
  在 bwrap **之前**、**宿主机上**执行它，非零退出即中止启动。脚本拿到 `TWIN_ID` / `TWIN_STATE` /
  `TWIN_TARGET` 三个只属于它的环境变量，不接收参数；它跑在挂载点建立之前（建出来的路径因此参与
  形态判断），以及两道"已经在沙箱里"的判断之后（从实例自己的沙箱里再启动时不会执行第二遍）。
  `gen` / `install` 就拒绝不存在、不是文件、没有执行位的脚本，`verify` 也回读它。
- **`bwrap.operand_bind`：让桌面递进来的那个文件可写**。一个词：`off`（默认，`gen` 写 `"off"`）/
  `self` / `parent`。桌面项 `Exec` 里的 `%U` / `%F` 是启动时才展开成 `"$@"` 的，写定义时那些路径
  还不存在，所以这不是一条 `bind` 而是一条**规则**：启动器认出绝对路径与 `file://`（`%XX` 解码、
  `readlink -f`），给每个发一条 `--bind-try <路径> <路径>`，追加在定义里所有参数**之后** —— 后挂载
  的胜出，于是递归 `~:~:ro` 底下那一个文件能升回可写。`self` 只升那个路径本身，`parent` 放宽到文件
  所在的目录（保存时要在旁边写临时文件再 rename 的程序要它）。它只**读** `"$@"`、不改写程序收到
  的参数；`/` 永远不绑（那是把 `bwrap.root` 那条决定关掉），`level: none` 配它会被指名拒绝。
- **`isolation.level: wrap`：沙箱但不改名**。这一档照常过 bwrap —— 有私有数据目录、自己的 `/tmp`、
  `bwrap.bind` / `bwrap.env` / `bwrap.extras` 全都照发 —— 只是**不造 alias**，程序从真实路径启动，
  窗口 `app_id` 与托盘 `SNI Id` 保持程序自己的值。它把一直绑在一起的两个轴分开了：沙箱
  （`Sandboxed`）与改名（`Renames`）。在此之前"不改名"只有 `none` 能说，而那同时意味着"不要沙箱"，
  于是既要私有数据目录、又不能改名的程序（多合一二进制、把 `argv[0]` 当命令名分派的 CLI 之类）
  没有可选项。随之调整的两处判据都按"过不过 bwrap"而不是"改不改名"来问：`gen` 照旧写沙箱基座
  （`bwrap.root` ＋ `--proc` / `--tmpfs` / 宿主 `/tmp` 那几行），`inst.Check` 照旧要求根挂载；
  桌面项正文则**不写** `StartupWMClass`（没有窗口会来认领它），`twin install` / `--dry-run` 也不再
  声称 `app_id` 等于 id。启动器少一道判断：`wrap` 没有"别名只在命名空间里"这条回读证据，所以
  `TWIN_INSTANCE` 等于自己的 id 时照常起 bwrap（重入就多一层，伪造的 `export` 也照样建沙箱）——
  拿一个更弱的判据补上那层冗余，换来的只会是一个静默关掉沙箱的开关；`TWIN_INSTANCE` 有值却**不是**
  自己的 id 时照旧交回宿主重跑。
- **`source.args`：程序自己的参数**。一行一条完整命令（按空格拆开，与 `bwrap.extras` 同一个写法），
  原样接在 exec 的程序之后、桌面环境用 `%U` / `%F` 展开出来的文件/URL **之前** —— 程序的开关该在
  操作数前面。它**不在 `bwrap` 节点里**，因为它不是这次 bwrap 调用的参数：`level: none`（直接 exec
  程序）与 `alias` / `redirect`（exec 别名）两条路都带上它，放进 `bwrap` 就会在 `none` 那一档凭空
  消失。启动器**不给它加引号**：这一行照字面接进去，`~` 与 `$HOME` 由启动它的 shell 展开
  （`--user-data-dir=$HOME/x` 因此是跨机器的写法），生成期也不做展开 —— 那会把跑 `gen` 那个人的
  家目录烤进一份要能搬走的定义里；值里有空格就按终端里的写法自己加引号（`--opt="a b"`）。`gen`
  写的是 `args: []`：源桌面项 `Exec` 里
  那些静态参数**不会自动搬过来**（`twin inspect` 会把它们列出来），要用就抄进这个键 —— 带什么参数
  是"这个实例该怎么跑"的决定，不是能从源程序推得的事实。
- **路径映射多了 `:dev` 模式（`--dev-bind`）**：`bind` 的一行写法现在有第三种模式 ——
  `源:目标:dev` 把它按 bwrap 的"allowing device access"那一档挂进去，给设备节点用。它是随
  "基座搬进 `profile.yml`"一起来的：那份定义一旦能把根收紧成 `--ro-bind / /`，它就得能表达
  "这条绑定带设备访问"，而这件事只有映射自己那一行能说。bwrap **没有只读的设备映射**
  （`--dev-bind` 天生可写），所以 `:dev` 与 `:ro` 不能同用 —— 同时写会被直接拒绝，而不是让其中
  一个悄悄赢：那样 `String()` 只能丢掉一个，等于改了用户写下的东西。`gen` 写的基座是
  `--dev-bind / /`，整个宿主本就带设备可用（含 `/dev`），所以这一条多半出现在收紧过根的定义里。
  （实测记一笔：bwrap 0.11 下 `--bind` 与 `--dev-bind` 对同一个设备文件结果相同，所以 `:dev`
  的价值在于**能写出来**，不是绕开 `--bind` 的某个限制。）
- **启动失败时，图形会话里会自己弹窗说清楚**：桌面项点出来的启动没有终端，脚本死在 `exec` 之前
  在用户眼里就是"点了没反应"，而这是 `twin verify` / `twin doctor` 补不回来的（等到能跑它们的
  时候，用户早忘了刚才点过什么）。现在生成的启动器自带这份报告：判据是**这一刻**是不是图形会话
  （没有控制终端 ＋ 有 `DISPLAY` / `WAYLAND_DISPLAY`），是就弹出窗口写明**哪一步没成**，把 twin
  自己的输出（`mkdir:` 那一句之类）一并显示出来，并写进 `~/.local/state/twin/<id>/launch-error.log`。
  弹窗工具按"**正文能选中复制**"挑：`zenity --text-info` → `kdialog --textbox` → `yad --text-info`，
  `xmessage` 与 `notify-send` 不在链里（复制不出来，这个窗口就白弹了）；三个都没有时只留报告文件，
  journal 里留一行它的路径。终端里跑的时候不弹也不写：那份错误本来就在用户眼前。这一层只管
  "**程序根本没启起来**"（启动器自己那几步 ＋ `exec` 本身）—— 程序跑起来之后退出码非零不算启动
  失败，`bootstrap.js` 特意逐字转发那个退出码。
  顺带修掉一个一直都在的静默失败：`mount_pair` 的源端建不出来时，它的失败会被目标端的成功盖住
  （调用方那条 `||` 让 `set -e` 在函数体内失效），最后由 bwrap 报一句跟真因无关的话
  （`Can't find source path …: Not a directory`）—— 现在那句话由启动器自己说。
- **托盘覆盖改成两条路，一次只走一条**：助手扩展被 shell 加载时**由它自己画图标** —— twin 写一份
  **中立文件表** `~/.local/share/twin/tray.d/<id>.json`（每实例一个文件，`twin remove` 删掉），扩展读它、
  在宿主渲染每个托盘项之前把自定义图标塞进宿主自己的"自定义图标"通道（`this._customIcons`）⇒ 画出来的
  东西与写 dconf 表**逐像素相同**，但**不需要会话总线**、也不必 read-modify-write 一个全局键。
  扩展不可用（未装 / 未启用 / 在 shell 的禁用列表里 / 列表读不到）时**回退到宿主 `custom-icons` 表**，
  也就是原来的行为。判据只有 `tray.ExtState.Usable()` 一个，`twin install` 选路、`--dry-run` 预演、
  `verify`、`doctor` 读的是同一个；走扩展那条路时还会把宿主表里本实例的那一行删掉（同一个图标不留
  两个来源）。**走了哪条每次都打印**：托盘那条输出明确写出"扩展读的那个文件"或"兜底：为什么"。
  扩展因此多了第二个职责（画图标），并会读 `disabled-extensions` —— 一个 uuid 可以同时在启用列表与
  禁用列表里，而后者才是"shell 会不会加载它"的答案。
- **`twin install --ext`（`twin reinstall --ext` 同形）**：装 shell 侧**托盘尺寸助手扩展**的开关 ——
  `install` 与 `reinstall` 是同一件事的两个入口（共用 `installAndCheck`），机器级那一半只在一边够得着，
  就等于「有哪些命令」取决于你走哪扇门；`reinstall --ext` 因此不接受 `<id>`（它不属于任何实例），
  `--refresh` 也一样。那份扩展是机器级的
  （一份服务所有实例、比任何一个实例活得久），挂在 `twin install` 上会让"包一个实例"顺手改掉一个
  与它无关的东西，并在每次重放快照时重做一遍 ⇒ 现在 `install` / `reinstall` 只**检查**它：缺了就在
  `🔍 自检` 那一段打一条 ⚠️（它是可选增强，不影响退出码），`verify` / `doctor` 各报一行。
  它与 `--dry-run` 同用（只报会写到哪几个文件），实例那三个选项（`-p` / `--force` / `--explain`）
  按名字拒绝而不是默默忽略。**它不占位置参数**：实例 id 收 `[A-Za-z0-9._-]`，任何裸词都同时是一个合法
  的实例 id，宾语位上的保留字会与用户能取的名字同形（`twin install extension` 装的是扩展，而
  `twin remove extension` 删的是实例）⇒ 机器级那一半走开关，宾语位留给实例。
- **`Taskfile.yml`**：构建与质量门收在一处 —— `task build`（版本号取 `git describe` 注入
  `main.version`）、`task check`（= `gofmt -l` ＋ `go vet` ＋ `go test`）。`task test` 自己把
  `GOTMPDIR` / `TMPDIR` 指到 `$HOME/.cache/gotmp`，本机那个"`/tmp` 只有 10 MB、链接测试二进制会
  `no space left`"的坑不必再手写环境变量。
- **托盘图标尺寸助手扩展 `twin-tray@edwinhuish.github.io`**：宿主对 `custom-icons` 的图标走
  `GIcon` → `St.Icon`，屏幕上多大由 `IconActor` 的**分配框**决定，而那个框只在 `_init()` 里按
  `PANEL_ICON_SIZE || 16` 写一次（`PANEL_ICON_SIZE` 在 gnome-shell 49 已删）⇒ 自定义图标永远 16px，
  而程序自己的位图跟着 `icon-size` 设置变。框是宿主在 JS 里写的，外面补不了，所以 **`twin install --ext`** 写一份
  **用户级**小时助手扩展进去（那件东西是机器级的，`twin install` / `twin reinstall` 只检查它
  并给出这条命令），把每个 `appindicator-*` 的框同步到它自己的 `icon-size`（同步发生在
  `notify::icon-size`，早于内容构建 ⇒ 位图那条路不受影响）。宿主是 **mode extension**，用户目录下的同名
  副本会被 shell 静默拒绝，因此助手是**新 uuid、并排运行**，不 fork 宿主。`verify` / `doctor` 各报它的
  状态；shell 只在启动时扫扩展目录 ⇒ 首次装好后要**注销重登一次**才启用得上，这一步不算失败
  （退出码仍 0）：它只是让图标变大，底下那条兜底的路一直在画。
- **`.github/workflows/ci.yml`**：push 到 `main` 与 PR 时装 Go（版本读 `go.mod`）、跑 `task check`，
  再 `task build` 并冒烟一次 `./twin version` —— 质量门只有 `Taskfile.yml` 一份定义，CI 不另抄。
- **`task release` 与 `task help`，`default` 从任务表里退场**：版本号的唯一来源是 tag（仓库里没有
  `VERSION` 文件，`main.version` 由 `git describe` 注入），所以"发一次版"就是"给 HEAD 打一个
  `vX.Y.Z`"——`task release` 交互输入版本号（回车取 patch +1，`task release -- 1.2.3` 也行），
  先跑一遍与 CI 相同的那道 `task check`，再打标签、只问一次是否推送。工作区脏、版本号格式不对、
  本地或远端已有同名 tag，都在打标签**之前**拒绝：等到推的时候才撞上，本地那个 tag 已经打好了，
  得手工删，而"删掉重来"正是发布最不该有的一步。任务表的第一行也不再是"看这张表"：`default`
  去掉描述后从 `task --list` 里消失（裸 `task` 照旧打印这张表），显式入口叫 `task help`。
- **终端输出着色 ＋ 状态字形**（新包 `internal/style`）：只在终端上着色，重定向 / 管道 /
  `TERM=dumb` 一律纯文本；`NO_COLOR` 强制关闭、`CLICOLOR_FORCE` 强制打开；stdout 与 stderr
  **各自判断**。判定走 `TCGETS` 而不是"是不是字符设备"（`/dev/null` 也是字符设备）。
  状态行统一用 `✅ / ⚠️ / ❌ / ➖`，与颜色表达同一件事，纯文本里也不丢信息。
- **`twin gen --explain`**：展开完整说明（推导出的默认值、`路径映射` 的三种修改粒度、
  照抄即可的 `rules.d` 模板、手工验证命令）。`--dry-run` 同样展开。
- **两段式 wrap：`twin gen` 写定义、`twin install <id>` 落盘。** `twin gen wechat` 只写一份
  `~/.local/share/twin/wechat2/profile.yml`（桌面项正文后来也归 `install` 生成，见下面的 Changed），
  并打印这个落点与下一步命令；改完再 `twin install wechat2` 落盘
  （桌面项 / 图标 / 启动器 / 宿主托盘 ＋ 自检）。
- `generate.Plan` / `Materialize` / `CheckInstall`：两半按**那份定义文件**相认（`<id>` 或 `-p` 指到
  哪一份），不重新推导 id —— 定义一写出来那个 id 就被占用了，重新推导只会悄悄挪到 `wechat3`。
- **实例定义的逐键说明**（`yamlz` 新增按键注释）：`profile.yml` 里每个键上面都写着它自己的说明。
  注释只参与渲染，`yamlz.Parse` 会丢掉它们 —— 这也是 `install` 不重写那份定义的原因（写回一次，
  手写的注释就没了）。
- **`profile.yml` 里的路径可以写成相对的，基准是那份文件自己所在的目录**：这些字段都收
  （`source.exec`、`source.desktop`、`override.desktop`、`override.icon.source`、`bwrap.bind` 两侧），
  解析只在 `inst.Load` 里做一次 —— 下游每个读者（bwrap 参数、建挂载点、图标、`verify`）拿到的是
  同一个绝对路径。让读者自己解析就等于按"用户当时站在哪个目录"解析，而那个目录没人选过。文件本身
  **不会**被改写回解析后的形式（相对形式留在盘上，配置、程序、状态目录才能放成一个整体搬走的
  bundle）；`~` 照旧由 `Paths.Expand` 在用的时候折叠成本机 home。两个例外：`bwrap.extras` 逐行照搬、
  依然不解析（只有 `~` 会被展开）；`rules.d` 里的相对路径现在**指名报错**（退出码 2）—— 规则服务
  这个程序的所有实例，它的相对路径该相对规则目录还是相对每个实例，没有答案。这些字段的键注释也跟着
  补了这句（文件是唯一的说明书）。

### Changed

- **`TWIN_INSTANCE` 不再写在 `profile.yml` 里，启动器也不再反复套娃**：这个变量说的是"这次调用在
  哪个实例的沙箱里"，是沙箱自己的事实，不是用户对一个实例的决定 —— `Build` 每次在 `bwrap.env` 那
  几条之后补上它，`gen` 不再写进文件。老定义里那一行值等于 id 时读的时候丢掉（twin 会加同一条），
  值不一致时**指名报错**（那是一个 twin 会覆盖掉、而终端上什么都不说的值）。同时启动器在准备任何
  挂载之前先判一次：`TWIN_INSTANCE` 等于自己的 id **且**别名路径存在（它只在命名空间里存在，
  install 从不在宿主上建它）⇒ 直接 exec 别名、不再起 bwrap。这条判断修的是"在实例自己的终端里
  再敲一次程序名"：那会在同一目录上做第二次 overlay，而别名那条挂载就在里面，内核直接回 EINVAL
  （实测；没有别名挂载时同样的嵌套能成功）。两个判据缺一不可 —— 只看环境变量的话，一个
  `export TWIN_INSTANCE=<id>` 就能让程序在**没有沙箱**的情况下跑起来。
- **`TWIN_INSTANCE` 有值却不是自己的 id ⇒ 交回宿主重跑，而不是再套一层**：那说明这一趟是在**另一个**
  实例的沙箱里被点起来的（被包裹的程序 exec 了另一个实例的启动器，或者有人在那个沙箱的 shell 里敲了
  它）。在那里起 bwrap 不是"多一层"，而是**错的那一层** —— 新沙箱的根就是父沙箱的根，父实例的
  overlay、私有 `/tmp`、私有数据目录全在里面，自己的别名却不在（别名只在它自己的命名空间里存在）
  ⇒ 程序从真实路径启动、窗口 `app_id` 退回原值，身份静默地丢了。逃出去只能由**外面**做：进了挂载
  命名空间的进程没有 `setns` 回去的权限（那要宿主 userns 的 `CAP_SYS_ADMIN`），所以启动器把这一趟
  交给宿主的 systemd 用户管理器 —— `systemd-run --user --quiet --collect --wait --pipe
  --setenv=TWIN_INSTANCE= -- "$0" "$@"`，它在宿主命名空间里重跑这份启动器（`TWIN_INSTANCE` 显式
  置空：管理器那份环境里一旦带着它就是无限的自我交回）。**交不回去时不退回嵌套**：找不到
  `systemd-run`，或者 `$XDG_RUNTIME_DIR/systemd/private`、`$DBUS_SESSION_BUS_ADDRESS`、
  `$XDG_RUNTIME_DIR/bus` 三条门路一条都不通，就以退出码 3 说清"这次来自哪个实例、请在宿主上直接
  启动" —— 一个错层的沙箱比一次没启动更糟，因为它看起来是成功的。两处代价照实说：交过去的那一次
  stdio 是管道、不是原来的终端；程序自己的非零退出码照原样传回（那不算启动失败）。`level: none`
  不在两道判断里 —— 它不建沙箱，没有第二层要叠，也没有别名会丢。
- **桌面项正文改由 `install` 生成，`gen` 从此只写一份文件**：正文（`override.desktop` 指的那份
  纯文本桌面项）的每一行都从源桌面项推得出来，`gen` 提前把它写出来换到的只有一件事 —— 那六个
  文案选项（`--name` / `--name-en` / `--comment` / `--comment-en` / `--keywords` /
  `--categories`）从此**只在文件还不存在时有效**，装过一次之后改了没反应、也不报错。这是这个工具
  最不该留的那类选项，所以它们连同 `inspect --name`（存在的唯一理由是预览"名字会参与关键词推导"，
  而那条规则本身没了）一起取消。`gen` 现在写出的是**一份实例定义**（默认
  `~/.local/share/twin/<id>/profile.yml`），桌面项正文由 `install` 在它不存在时按源桌面项生成
  （`generate.DeriveBody` 仍是唯一那份推导，只是调用点从"可能有 flag"的那一侧挪到了"没有 flag"的
  这一侧），此后每次 `install` 依旧只**逐字复制**它。想改菜单里那几个字：装一次、编辑那份文件、
  `twin reinstall <id>` —— 那份文件从第一个字节起就是你的，这条没变。
  跟着搬的还有两样东西：正文那五行推导（`Name` / `Name[en]` / `Comment` / `Keywords` /
  `Categories`）从 `gen --explain` 移到写它的那一步（`--dry-run` 的预演把它们印在正文那段底下，
  `install --explain` 打印它们），关键词推不出来时的那条警告同样落到 `install` 生成正文的那一刻
  （它在 `gen` 里几乎不可能触发：程序基名本身就是候选；真正会触发的是"源桌面项已经不在了"那条
  路）。`printDerived` 的表头因此改由调用方给 —— `gen` 那批是"改那份文件即可覆盖"，`install` 那批
  是"这份正文是怎么推出来的"，一句话没法同时对。
  老定义**不需要改**：`override.desktop` 那个键没动，`gen -o` 也照旧把正文带到新定义旁边（正文
  的落点一直是"定义所在目录 ＋ 定义里写的相对路径"）。`inst.ResolveAgainst` 随之没有调用者
  （只有 `gen` 需要在没跑过 `Load` 时解析那个相对路径）而被删掉。

- **`bwrap` 节点只剩四个键，一次 bwrap 调用的参数全在里面**：`root`（一个词，见下一条）、`bind`
  （有形状的挂载）、`env`（`--setenv`）、`extras`（**其余全部**参数，一行一条完整命令，按空格拆开）。
  原先 `proc` / `tmpfs` /
  `remountRO` 各有自己的键，理由是"一个用完即弃的 tmpfs 不是平铺 token 列表说得清的"；改回来的理由
  只有一个：**它们和 `extras` 本来就是同一次调用的两半**，分成两份列表之后，"哪一条压住哪一条"
  没有任何地方写着 —— 宿主 `/tmp` 那一支就是被这个逼进 `bind` 的（它得排在 `--tmpfs /tmp` 之后，而
  两个列表的落地位置是 `extras` 在前、`bind` 在后）。一行一条的列表里行序就是命令序，那件事于是
  退化成"写在后面"：`--tmpfs /tmp` 那一行的下面再写一行 `--bind /tmp /tmp`，宿主那个 `/tmp` 就回来了，
  **两行都留在文件里**，读者不必记得去别处删一行（`twin gen <源> --no-tmpfs` 写的就是这样一份）。
  代价与边界照实说：一行按空格拆开就是它的全部理解方式，所以 **`extras` 的值里不能有空格**（twin
  不知道任何 bwrap 选项的元数，也不打算开始猜；带空格的路径属于 `bind`，那一侧是真解析的）；
  `--remount-ro` 现在也只是一行，收紧 `bind` 的目标时写在哪一行都成立（它仍由 `Build` 统发在所有
  映射之后），只有目标本身也是 `extras` 里的一行时才要守行序 —— 这是唯一一处靠人守的规则。
  五个旧键**全部指名报错**并给出新写法，不读成"没设置"：`bwrap.proc` / `bwrap.tmpfs` /
  `bwrap.remountRO`、更早的 `bwrap.extra`、以及刚改过名的 `bwrap.args`。读错的后果是交给 bwrap 一个
  什么都没挂的命名空间，而那条失败信息里不会有一个字提到 twin。`config.toml` / `rules.d` 里的
  `tmpfs` / `bind` / `[bwrap] args` **不受影响**：它们描述的是"这个程序的数据放在哪"这类应用知识，
  服务多个实例，不是一次调用 —— 生成实例时才摊成上面那四个键里的东西。

- **启动器里的 token 只在非加不可时才加引号**：`--dev-bind / /`、`--proc /proc`、
  `--ro-bind /opt/wechat/wechat /opt/wechat/wechat2` 现在读起来就是它们交给 bwrap 的样子。全量加
  引号不是"更保险"的那一侧，是**读不动**的那一侧 —— 这份脚本被打开的时刻正是有东西坏了的时刻，
  而 `'--dev-bind' '/' '/'` 逼着读者先剥掉引号才看得见映射。引号留给 shell 会读成另一种东西的
  token（含空格、`$`、反引号、glob 字符、bash 的 `{}`、`~`、以及引号自己）和空串：空串写成裸字
  会**消失**，而不是当一个参数交出去。`twin install --dry-run` 的「🧱 bwrap 调用」与文档里的示例
  同步改口 —— 它们和启动器走的是同一个渲染（`sandbox.Sh`），改两处就是给同一条命令两份说法。

- **`profile.yml` 里的注释瘦身：每个键的说明最多三行**（`bind` 那段从 17 行压到 3 行，整份文件
  的注释从 85 行降到 46 行）。这份文件是给人**当场读**的：注释一旦淹过内容，读者就跳过它，
  而它是这些键**唯一**的说明书（终端不重复任何键）。删掉的是"查得到、或别处已经说过"的那部分：
  Docker 卷写法的逐条展开（压成一行）、`net` 那条的后果、托盘两条路的实现细节（都在
  [`docs/configuration.md`](docs/configuration.md) §4 与 [`docs/architecture.md`](docs/architecture.md) §7.1）。
  新加的 `TestEveryNoteFitsInThreeLines` 守着这条线 —— 下次往这里加注释会被它拦下。

- **根挂载有了自己的键：`bwrap.root: ro|rw|dev`**（一个词，就是 `--ro-bind / /` / `--bind / /` /
  `--dev-bind / /`；`gen` 写 `dev`）。`--dev-bind / /` 原先以两个 token 的形式躺在选项列表里，
  上一轮搬进 `bind` 写成 `/:/:dev` —— 它是整个宿主根的**一条挂载**，而挂载写在挂载的节点里本来是
  对的；打回一个键的理由只有一个：**它的位置不由文件决定**。`sandbox.Build` 永远把它发在所有挂载
  **之前**（排在 overlay 别名之后，宿主的目录会盖回程序的运行路径上，别名和程序一起消失），于是
  写在 `bind` 里等于告诉读者这份文件的顺序对它有含义 —— 而它恰恰是唯一没有那种含义的一条。
  三段式 `/:/:dev` 也不是"换这个程序的根"该有的入口：改这个键就是改一个词。
  三处都能说根挂载，`Build` 认全部三处（键、`bind` 里那条 `/:/…`、`extras` 里的 `--dev-bind / /`），
  老定义照旧工作；**说两遍会被拒**（`root` 与 `bind` 里那条同时存在：两条挂载都会发出去，谁赢就成了
  发射顺序的事）。会改名的 level 之下三处都没有才拒绝 —— 有沙箱就必须有一个根挂载，少了它程序会在
  一个什么都没挂的命名空间里"找不到自己"，而那条失败信息里不会有一个字提到 twin。
  终端那边同步改口径：`install` 与 `gen --explain` 的「路径映射」**滤掉老定义里那条根挂载** ——
  不只是观感，`uncoverHints` 拿映射的**目标端**做前缀比较，根的目标端是 `/`，留下它那段"可能的
  状态目录"会永久闭嘴；启动器与 install 也不给根建挂载点（两端都是 `/`，本来就在那儿）。
  `/:/ro` 这种两段写法照旧指名拒掉：它会被读成"把根挂到 `/ro` 上"，沙箱里就没有根了。

- **`profile.yml` 的 `bind` 搬进 `bwrap` 节点（现在叫 `bwrap.bind`）**：它和那份选项列表是同一次
  调用的两半 —— 先是选项列表，然后是这些挂载 —— 所以写在同一个节点里，读的人不必跨半个文件把
  "这条映射会变成哪条 bwrap 选项"拼出来。写法没变（`源:目标[:ro|:rw|:dev][:try]`）。**顶层 `bind`
  指名报错**而不是当"没有映射"读掉：前者说"程序的数据挂在哪"，后者说"什么都没挂"，而后者的后果要到
  程序看不见自己的文件时才暴露，那时离这次编辑已经很远。`rules.d` 里的 `bind` **留在顶层**：那份
  文件描述的是应用知识（旁边还有 `keywords` / `tmpfs` 这些与 bwrap 无关的键），服务多个实例，不是
  一次调用。受影响的人只有一处要做：把 `bind:` 那一段缩进到 `bwrap:` 下面。

- **路径映射多了 `:try` 后缀（可选映射）**：`源:目标:ro:try` 发出 bwrap 自己的 `--ro-bind-try`
  （可写的写 `:rw:try`、带设备的 `:dev:try`），也就是"源不存在就整条跳过、不报错"。它是给**程序第一次
  运行才会建的目录**准备的：普通 `--bind` 把"还没有这个目录"变成"程序起不来"，而在 twin 这一侧替它建
  一个空的源，等于替这个程序回答了它的数据在哪 —— 两件都不该发生，所以这条写法是唯一诚实的那个。
  它只在源真的不在时跳过；源在那儿时两种写法是同一条挂载。`:try` **必须跟在写全的模式后面**：
  `源:目标:try`（三个冒号段）会被指名拒掉并给出正确写法 —— 把这它读成第四种模式是凭空发明一种模式，
  而把 `源:try`（两段）读成可选映射会**悄悄吃掉**用户写下的目标路径，映射正是这份包裹里"猜错了不
  出声"的那一类。

- **`env` 从 `exec` 搬进 `bwrap`，并从映射改成列表**（`exec.env` → `bwrap.env`，`isolation.tmpfs` 的
  `/tmp` 那条则改写成 `bwrap.extras` 里的一行 `--tmpfs`）。**指名报错**，不读成别名：一个参数两个
  写法，就是一份文件开始跟自己吵架。形状从 `键: 值` 改成 `- 键=值`，等号只在第一个处断开（所以值里
  可以再有等号与冒号，`OPTS=--a=b`、`PATH=/a:/b` 都是合法的），值可以是空的（`LC_ALL=`），键名不能带
  空格 —— 分隔符从冒号改成等号是因为**这两半的默认读法就不同**：等号是 shell / `docker -e` /
  systemd `Environment=` 里那个写法，而值里出现冒号才是常态（`PATH`、URL），旧写法逼着读者去数哪个
  冒号是那个分隔符。
  顺带修掉一个一直没出声的 bug：`tmpfs` 里的 `~/…` 以前**原样**交给 bwrap（那是一个名叫 `~` 的
  目录），现在和 `bind` 一样在用的时候展开成本机 HOME。
  `rules.d` 里的 `bind` / `tmpfs` **仍在顶层**：那份文件描述的是应用知识，服务多个实例，不是一次
  调用。受影响的人只有一处要做：把 `exec.env` 改写成 `bwrap.env` 里的列表。

- **沙箱基座搬进 `profile.yml`**（行为变更）。原先基座是硬编码在 `internal/sandbox` 里的
  （`--ro-bind / /`、`--dev /dev`、`--dev-bind-try /dev/dri /dev/dri`、`--proc /proc`、
  `--bind /run/user /run/user`，外加一个 `/tmp` 分支），于是**「这个程序拿到哪个根」成了定义里唯一
  随程序而变、又完全表达不了的决定**：需要 `--dev-bind / /` 的程序（要碰设备、要自己建沙箱）唯一能
  开口的地方是透传区，而透传区排在**所有映射之后** —— 在那里重新绑一次根，会把前面每一处挂载都盖掉，
  "改基座"于是与"改不了"是同一件事。
  现在 `twin gen` 把基座写进那份定义（根是一个词，其余都是一行），`sandbox.Build` 一字
  不改地照发，twin 不再自己补任何参数 —— 启动器里渲出来的、`--dry-run` 里看到的，就是文件里那一份。
  新基座：`bwrap.root: dev`（整个宿主根含设备挂进来，就是 `--dev-bind / /`）＋
  `bwrap.extras` 里的 `--proc /proc`、`--tmpfs /dev/shm`、`/tmp` 那一行、`--die-with-parent` ＋
  `bwrap.env` 里的 `TWIN_INSTANCE=<id>`。
  `--dev-bind / /` 的取舍写在明处：**设备可用，代价是根不再是只读的**（twin 是身份工具，不是安全
  边界），`/run/user` 与 `/tmp` 的可写因此天然成立，专为"但求可写"而写的 `--bind X X` 全部不再需要；
  想收紧就把那个词换成 `ro`，代价是自己补回设备与 `/run/user`（文件里那段注释就在这个键旁边）。
  **`/tmp` 那一条属于基座**：它是"用哪个根"的延伸，所以写进 `bwrap.extras` 而不是 `isolation.tmpfs`
  那条列表（后者现在只装**额外**要盖成空目录的路径，而且生成时就摊成 extras 里的行）。两个方向都
  必须是**可写**的：走 tmpfs 的程序拿空的私有 `/tmp`，X11 那一路拿宿主那个（tmpfs 会把
  `/tmp/.X11-unix/X0` 一起带走）——"存在但写不进去"不是第三种选择，它正是只读根悄悄产生的状态。
  旧的 `bwrap.extra`（实例定义、`config.toml`、`rules.d` 三处同名）**指名报错**而不是当"没有额外
  token"读掉：两者语义不同（`extra` 只装你追加的，现在那份列表连基座一起装），读错会交给 bwrap 一个
  什么都没挂的命名空间，而那条失败信息里不会有一个字提到 twin。
  受影响的人只有一处要做：把旧的 `bwrap.extra` 内容补进新生成的 `bwrap.extras` 尾部。

- **桌面项正文从 `profile.yml` 的六个键变成一份纯文本文件，四个节点按「这是谁的话」重排**：
  显示名、说明、关键词、菜单分类原先各是一个配置键（`desktop.name` / `keywords` / …），于是"想让
  菜单里显示别的字"要在配置里改一行、再 `install` 一遍 —— 那是用两步做一件文本编辑。现在它们是一份
  `<id>.desktop`：`gen` 生成**一次**，`install` 每次把它**逐字复制**成
  `~/.local/share/applications/<id>.desktop`，`override.desktop` 指出它在哪（相对路径，所以定义与
  正文能放成一个整体搬走的 bundle）。改它就是在改最终结果；它顺便回答了"装出来的到底是什么"。
  正因如此，`install` 再也不会重写它：那份文件从第一个字节起就是用户的文档，重写一次等于用推导覆盖
  用户的编辑 —— 与 `profile.yml` 同一条规矩。缺文件时才按 `source.desktop` 重新生成一份。
  同一趟里各节按"这是谁的话"重排：`exec` 拆成 `source.exec`（程序在哪）与 `source.desktop`（源桌面项），
  `desktop` / `icon` / `tray.override` 收进 `override`（twin 覆盖了什么），`identity.level` 归到
  `isolation`（这台程序怎么跑）。旧名字一律指名报错并给出新位置，不读成"没设置"。
  `--explain` 的推导表里，正文那五行写成 `override.desktop Name` / `Name[en]` / `Comment` /
  `Keywords` / `Categories`：它们说的是**同一份文件**，键因此是"文件 ＋ 里面哪一行"。

- **裸 `twin`（无参数）等同 `twin --help`，退出码从 `2` 改成 `0`**：那时用户没有表达任何动作，
  能回答的只有"这个工具是什么" —— 而这里一个字都没写错，按用法错误收尾会让 `twin || …` 这种写法
  把一次提问报成故障。打印的内容本来就与 `--help` 逐字相同，变的只是退出码那把尺子。

- **受限机器上优先"让 twin 自己装那份 AppArmor profile"，跳板降为兜底**（行为变更）：
  `userns.trampoline = "auto"` 原先一上来就去找一个已安装的 Electron 应用、借它的标签让 bwrap 副本
  建出嵌套 user namespace —— 不需要任何权限，代价是把一个包裹的寿命挂在了别人家的程序上（那个应用
  卸载/改名，实例就起不来），而"这台机器上恰好装了什么"会悄悄决定一次安装的结果。现在先走 twin
  自己那份：`twin install` 写 `/etc/apparmor.d/twin-bwrap` 并 `apparmor_parser -r`（两条命令经
  `sudo`，**一次密码**；AppArmor 每次开机重读 `/etc/apparmor.d`，所以重装、重启都不再问），
  `sandbox.Resolve` 一旦认出它，启动器里写的就是私有副本、不需要跳板。装不成才退回跳板，而且
  理由与后果都打在 `🧱 沙箱方案` 那一段：问不到密码（没有 `sudo`、标准输入不是终端）或者那一次
  没装成时，"跳过自动安装"后面紧跟着"没装 profile：退回借一个已安装 Electron 的标签"。两条都不行
  才打印 profile 全文并以退出码 3 收尾。`userns.trampoline` 的取值含义随之调整（`"off"` 仍然是不走
  跳板，显式路径仍然优先于自己装），`doctor` 那一行与 `docs/apparmor-userns.md` 的路线表也跟着改
  （现在是从 A 到 D 五条）。取证方式：scratch HOME 下 `--dry-run` 打印的是"会用 sudo 装一份…" ——
  预演演的是真装会走的那条路，不是自己给自己预言一次失败；没有终端时真跑一次，打印"跳过自动安装"
  并退回 `/usr/share/code/code`，把它写进了启动器。

- **可选的东西不再挡在"还差一步"里**（行为变更）：托盘尺寸助手扩展只是把托盘图标画成面板那么大 ——
  没装它，兜底那条路照旧画图标，只是小一圈。原先 `verify` 把它标成 `Manual`，于是
  `twin install` / `twin reinstall` 会以**退出码 3** 收尾，并在末尾那段
  `✋ 还差一步（必须由真实图形会话执行…）` 清单里与"宿主表写不进去（无会话总线）"并列 ——
  一个可选项因此读起来和一件非做不可的事一模一样，而那个码正是脚本用来判断"回来再跑一次"的。
  现在：扩展的每个状态都只是 ⚠️（文案里写明是可选增强），不进退出码；`twin install --ext` 装完
  就是装完了（三步照旧打印，退出码 0）；末尾那段清单**整个删掉** —— 非 OK 项（含 `Manual` 的）
  一律就地打印在 `🔍 自检` 那一段里，退出码规则不变（`Manual` 且非 OK ⇒ 3）。

- **实例定义里那几处跟不上现状的键说明改掉了**（措辞变更）：`override.tray` 还说"把宿主托盘覆盖表
  指向本实例"，而托盘早就有两条路（助手扩展读的中立文件表优先，宿主表兜底 —— 走哪条是机器的事）；
  `override.icon.style` 把 `number` 写成"居中大数字"，其实它是右下角的圆形，而且三种风格现在都贴齐
  图标的右边缘与下边缘；`isolation.level` 的 `redirect` 只说"多写一条扩展规则"，没说是哪份文件
  （`~/.config/twin/rules.d/<id>.json` 的 L5 规则，给 shell 扩展改判窗口→应用的映射）；
  `override.wm_class` 补上了"别依赖它（Wayland 认领窗口的是别名基名）"；`bwrap.extras` 的"不猜
  arity"改成"不猜每个选项的元数"，并写明它是 `基座 → config.toml → rules.d → gen 的 -- 透传区`
  合并后的最终列表。
- **角标改成贴齐图标的右边缘与下边缘**（行为变更）：原先它缩在画布内 4%（256px 下 10px），为的是
  不让圆角图标的右下角切到它。这个取舍是反的 —— 角标是 16px 面板里那张图上唯一还要数得清的东西，
  那道缝让它看起来浮在图上，而不是标在这个图标的角上。现在 `corner` / `number` / `dot` 三种风格都
  贴齐（圆形与两条边相切，圆点也是）：图标自己是圆角、或者图标主题再圆一次角裁到角标，都不再让
  角标让位。
- **`twin gen` 的落点改到实例自己的目录，`install` 不再拷贝一份定义**（行为变更）：原先 `gen` 写在
  当前目录的 `./profile.yml`，`install` 读它、并在 `~/.local/share/twin/<id>/profile.yml` 写出一份
  存档快照。现在 `gen` 直接写 `~/.local/share/twin/<id>/profile.yml`（`Paths.Profile(id)`；id 由
  `Plan` 推出，落点因此在 `planInstance` 之后才算），`install <id>` 与 `reinstall <id>` 读的就是
  那一份，`Materialize` 见到"定义已在此处"（`definitionIsHere`）**不重写它** —— 写回一次就是一次
  `yamlz` 解析往返，用户手写的注释与排版会没。理由有两条：**找得回来**（"当前目录"只是你当时站的地方，
  换个 shell 就找不到了，而它必须跟 `$HOME` 派生）与**一个 id 一份**（包第二个程序不会撞上第一个的
  定义）。要放别处仍旧 `-o`，那时才在实例目录里另写一份存档记录（`RoleSnapshot`）供 `reinstall`
  重放；两个角色从此是同一个文件名的两种来路，头注释各自指向读它的那条命令。
- **`twin install` 收 `<id>` 或 `-p <文件>`**（行为变更）：`twin install <id>` 读那个实例自己的定义
  （`gen` 之后最自然的下一步），`-p <文件>` 读你指定的那一份（配置放别处、或并排放几份时用它）。
  两者同时给、以及两个都不给都是用法错误（退出码 2）：同时给会让其中一个被静默忽略，都不给就只能猜
  要装哪个实例。`twin reinstall <id>` 与 `install <id>` 因此是同一件事的两个入口（同一个文件、同一段
  `installAndCheck`），动词保留。宾语位上从此只有实例 id，机器级那半仍是开关 `--ext`（任何裸词都是
  合法 id，保留字宾语会与用户能取的名字同形）。
- **`twin gen` 的下一步命令改成 `twin install <id>`**：定义不再落在当前目录，而"装哪一份"从此由
  实例 id 指名。
- **`reinstall --refresh` 补上的值不再写回文件**（行为变更）：那份定义现在是用户的文件，而解析往返会
  丢掉注释与排版 ⇒ 补上的字段只用于这一次落盘（输出里说明了这一点），想留住就照它改文件。
- **`twin list` / `twin verify` 说"还没落盘"而不是"上一次安装没走完"**（措辞变更）：定义由 `gen`
  写下，实例目录里因此可以先有文件、后装产物 —— 那种状态不是失败，只是还没装。
- **实例配置统一叫 `profile.yml`，`install` 的读取开关改成 `-p/--profile`**（行为变更）：
  `gen` 写在工作目录的那份原叫 `config.yml`，而 `install` 按它渲染出的存档一直叫 `profile.yml` ——
  同一个 schema、两个名字，读者要记两套词汇，文件之间也就多了一条"名字即角色"的隐含约定。现在
  两处同名，区分只剩头注释里那句"改完敲哪个命令"，而那句本来就必须写准。`-c/--config` 是随之而来
  的改名：读的那份文件不叫 config 了，选项也不该叫 config。旧拼写**被指名报错**（退出码 2，不再
  静默忽略），`gen` 的 `-o/--output` 不变 —— 它描述的是"这次写到哪"，不是文件的角色。
- **两段式 wrap：`twin new` 拆成 `twin gen`（写配置）与 `twin install`（落盘）**（行为变更）：
  一次 wrap 里唯一随程序而变、又猜错了不出声的是"隔离哪些数据目录"，所以先把它落成一份能读能改
  的文件，安装才是另一件事。`install` 因此**不接受任何描述实例的选项** ——
  "带着描述实例的选项去装一个已存在的实例"这件事不再是运行时判断，而是动词拆分本身。
- **`twin remove` 不带 `--yes` 时改成交互确认**（行为变更）：先列出将要删的文件，**再问一次**，只
  接受 `y` / `yes`（大小写都行），其余任何回答 —— 直接回车、拼错、Ctrl-D —— 都按"不删"处理。
  标准输入不是终端时不提问、只预览并给出那条显式命令：提问没人能回答就是卡住，这与装 AppArmor
  profile 那一步是同一条规矩。`--yes` 仍是不提问的那个开关，脚本与 CI 不受影响。
- **选项表移进 `twin <命令> -h`，文档不再复述它们**（`-h` 的输出因此变长）。默认值与可接受取值原先
  只写在 `docs/cli.md` 的表里 —— 于是"文档说默认 `alias`、程序默认别的"这种分叉没有任何一处能自证。
  现在它们与实现同一次编译。`--` 透传区、以及"`install <id> | -p <文件>` 二选一"这类 PrintDefaults
  打不出来的用法也收在 `-h` 里；`docs/cli.md` §3 随之从逐 flag 的选项表收成"选项在哪"。
- **`twin new` 默认不再安装任何东西**（行为变更）：它现在只写一份配置。要以前那样一步到位，
  用 `twin new wechat --publish`（或在没有待落盘配置时直接补 `--publish`）。
- **`twin new` 的默认输出压到最短**（行为变更）：只报快照路径与下一步，逐键说明搬进 `profile.yml`
  的注释里。唯一保留的一行是"一条映射都没有"的警告 —— 它是这个命令唯一可能留下、而别处不会再
  报的后果。为此 `bind` 改为**无条件写出**（空时是 `bind: []`），那句话在文件里才有落点。
- `twin regen` 与 `twin new --publish` 合并到**同一条安装路径**，所以不会出现"publish 会做、
  regen 不做"的差别。
- 有一份待落盘的配置时，`--name` / `--comment` / `--keywords` / `--categories` / `--icon` /
  `--badge` / `--level` / `--tmpfs` / `--no-tmpfs` / `--no-tray` 与 `--`
  透传区会被**拒绝**（退出码 2）：那份快照才是真源。同样地，待落盘的配置不只一份时要求 `--as`
  指名，拒绝猜。
- `twin list` 用 `← 未落盘` 标注配置已写、还没安装的实例，并在表尾给出收尾命令；
  `twin verify` 对未落盘实例只报这一件事（附收尾命令，退出码 `1`），不再连锁失败。
- `路径映射` 的"改它"提示改成两条明确的路：`rules.d` 管以后新建的实例，实例快照管这一个。
- **路径映射统一成一行一条字符串**（行为变更，配置文件格式变了）：`bind` 从 `[[bind]]` 表
  （`canonical` / `private`）改成 Docker Compose 卷的写法 `源:目标[:ro]` —— `源` 是数据实际所在，
  `目标` 是程序看到它的位置，与 bwrap 的 `--bind` 同向。单写一条路径表示"挂回自己"（原地升回
  可写）。`rules.d` 与实例快照用同一套写法，落盘、快照、`--dry-run` 预览也共用它。
  旧的 `[[bind]]` 表**被指名报错**，不会被当成"没有映射"读掉 —— 把"数据在哪"读成"数据共用"
  正是这个工具存在的理由所要防的那种静默失败。
- **CLI 移除 `--map` / `--rw`**（行为变更）：路径映射只能写进 `rules.d/<程序>.toml`（管以后新建
  的实例）或实例快照的 `bind`（管这一个）。一条映射正是最该在安装任何东西**之前**被读一遍的
  东西，而命令行参数没人会回头再看第二眼；`--tmpfs` 不受影响。
- 快照里的 `map.bind` 移到根层 `bind`：整个文件已经没有别的东西需要 `map` 这一层。
- **实例快照改为 YAML，文件名 `instance.toml` → `profile.yml`**（新包 `internal/yamlz`，自写的
  最小 YAML 子集）：schema 本来就是嵌套的（`identity` / `exec` / `isolation`），
  嵌套文件读起来是层次，而不是一堵 header 墙。旧 `instance.toml` **不再被读取**，但只要它还在
  就会被**指名报错**（`twin list` / `twin verify` / `twin regen`），而不是让一个真实例从所有
  命令里悄悄消失。

### Fixed

- **发布流水线打不出包：`task build` 的落点被 `bin/` 前缀悄悄改写**。`Taskfile.yml` 把二进制的
  落点拆成 `BINDIR` ＋ `BINARY` 两个变量，而 `release.yml` 要把它放进暂存目录时只能传给后者
  （`BINARY="dist/linux-amd64/twin"`）—— 于是那个路径被折成 `bin/dist/linux-amd64/twin`，紧接着
  `tar` 报的是 `twin: Cannot stat: No such file or directory`：一句指着错的地方的话，它看不出
  真正错的是构建落点（v1.0.4 的发布就卡在这里）。现在落点是**一个**变量 `OUT`（默认 `bin/twin`），
  要指到别处就传一个完整路径，前缀不会再加一层；打包那一步也在 `tar` 之前先问一句"产物在不在
  那儿"，落到别处时报的就是这件事本身。本地 `task check` / `task build`（默认 `bin/twin`，CI 的
  冒烟读的就是它）行为不变。

- **`profile.yml` 里一个键后面什么都不写（`extras:`）现在读成空值**：手工把一整段列表删光之后，
  留在文件里的正是这一行 —— 而它以前是一句语法错误（"键 `extras` 后面没有值。要空字符串写 `""`…"），
  于是最普通的一次编辑被当成文件坏了，还把人指去写 `""`：同一个"空"的另一种拼法。现在
  `extras:` / `extras: []` / `extras: ""` 是同一件事，取值由键自己的类型决定（路径是空串、列表是零条、
  开关是 false），所以没有"null 还是空串"要猜。键仍然算**写了**（所以 `bwrap.extra` / `bwrap.args`
  那种旧名字照样被指名报错），而空列表真的意味着坏事的那一次也没被宽容掉：三处都没有根挂载的定义
  仍然指名报错。
- **沙箱里的 `/tmp` 是只读的**：`--ro-bind / /` 不会把宿主的 `/tmp` 原样留着，它把 `/tmp` 变成
  只读 —— 而没被一条 `--tmpfs /tmp` 盖住的 `/tmp` 就落在这个状态里。于是任何要建临时目录的程序都
  在别处报错：Chromium 的单实例 socket 建在 `base::GetTempDir()`（`$TMPDIR`，否则 `/tmp`）下的
  一个 `mkdtemp` 里，`mkdir` 拿到 `EROFS` 就打印
  `[ERROR:chrome/browser/process_singleton_posix.cc] Failed to create socket directory` 并放弃
  单实例锁 —— 一条关于 socket 的报错，来自一个用户刚包上的程序（WorkBuddy / Electron 实测）。
  现在 `/tmp` 两条路都通、两条都可写：走 tmpfs 的程序拿到一个空的私有 `/tmp`，不走的（X11 那一路，
  tmpfs 会把 `/tmp/.X11-unix/X0` 一起带走）拿到宿主的 `/tmp`。

- **生成的启动器把"源是文件"的映射建成了目录**：`mkdir -p` 有个它表达不了的事 —— 挂载点要在
  宿主机上先存在（bwrap 看到的根是只读的，`Can't mkdir parents …: Read-only file system`），
  但一条映射的两端必须是同一种东西（文件挂到目录上 bwrap 直接拒绝）。旧写法对每个端一律
  `mkdir -p`，于是单个配置文件的映射（`bind = ["…/vlcrc:~/vlcrc"]`）被造成一个目录，
  程序写自己的配置时拿到 `EISDIR`；而若那一端**已经**是文件，`mkdir -p` 会报 `Already exists`，
  `set -e` 于是让整个启动器在 exec 之前就停住 —— 程序根本不会启动。现在启动器先判形态：两端
  按磁盘上**已有的那一端**取形，都不在时按目录；文件那一侧建的是它所在的目录 ＋ `touch` 它自己，
  已经存在的路径一个指头都不碰（那是程序自己的数据）。`twin install` 用同一条规则建私有侧，
  否则它会先把那个私有副本造成目录，而启动器不碰已经存在的路径 —— 那个错误会一直留着。

- 图标合成先裁掉透明边距：官方图标画的时候留了约 4.5% 的透明边距（给不同桌面环境的间距差别
  留余地），而程序自己往托盘发的位图是满铺的 —— 于是 twin 生成的图标在托盘里看着比它替换掉的那
  张"小一圈"。这不是缩放比例不对，是画布里有空气：`Compose()` 现在先 `trimAlpha` 再 `scaleTo`，
  让作品占满画布，并把这件事写进合成报告（只在真的裁掉东西时出现）。

- 文档里残留的旧动词（`twin new` / `twin new --publish` / `twin regen`）：README、`docs/*` 与
  `CONTRIBUTING.md` 改成现行的 `twin gen` ＋ `twin install` / `twin reinstall <id> --refresh`。
  手工验收的命令补齐了两段式 —— `gen` 把 `config.yml` 写在**当前目录**，原先那种写法会在仓库根目录
  里落一份配置。
- `inst.List` 不再把 `~/.local/share/twin/bin/` 当成一个坏掉的实例 —— 只要这台机器包过
  Chromium 系程序（`bin/` 里是共享的 bwrap 副本与跳板脚本，没有 `profile.yml`），
  `twin list` 就会整个失败。没有快照的空目录一并跳过。
- README 里 `launch` 示例行末尾残留的一段无关文本。

- **安装阶段的默认输出精简为一屏**：产物清单 ＋ `路径映射` ＋ 下一步。推导值、规则模板、候选状态
  目录、"改它该编辑哪个文件"、手工验证步骤移入 `--explain`（它们本来就在 `profile.yml` 里，或一条
  命令可达）。`路径映射` 的默认形态压到"几条 / 来源 / 每条指向哪"。
- **自检只在有问题时才开口**（行为变更）：`twin install` 默认不打印那几条 `✅` —— 它们确认的正是这
  一次刚写下的文件 —— 只在有非 OK 项时打出该节，并附上修它的命令；通过项也不再带修复命令（那会给
  读者一条他没有的问题的命令）。枚举每一条仍然是 `twin verify` 的职责，`--explain` 也照旧全列。
- 成功的步骤不再各自留一句备注（如图标那句 `wrote 256x256 PNG to …`）：那个路径就在上面几行的产物
  清单里，重复一遍只是英文噪音。
- **桌面项文案收进 `desktop:` 一节**（配置文件格式变了）：`name` / `name_en` / `comment` /
  `comment_en` / `keywords` / `categories` / `source` 从根上移进一节，它们回答的是同一个问题，且
  留空一律表示"沿用源桌面项"。旧写法**仍然读得懂**（根上的 `name` 没有第二种解释），下一次
  `install` / `reinstall` 会把它改写成 `desktop:`。
- **用法错误只打印那一行**（行为变更）：未知子命令、未知选项不再附带整份 `usage`（Go 的 `flag`
  默认会把 `Usage of gen:` 连选项表一起印出来）；help 的出口是 `twin --help`，逐命令的选项表是
  `twin <命令> -h`（退出码 `0`，那是提问不是犯错）。
- `twin list` / `twin remove` / `twin doctor` / `twin verify` / `twin inspect` 的输出统一带上
  字形与段落标题；`twin remove` 的预演把存在的产物打 `✅`、不存在的打 `➖`，末尾给出下一步命令。
- `twin list` 末尾点出 `twin remove <id>` —— 它是卸载分身的唯一动词，不该只藏在 `--help` 里。
- `generate.Unwrap` 补上契约测试：只删本实例的产物、默认保留私有数据、**绝不牵连别的实例**
  （它是 twin 唯一不可逆的操作，静默回归等于丢数据）。
- 文档：`docs/cli.md` 新增"输出与颜色"一节与 `--explain` 说明；`docs/development.md` 与
  `AGENTS.md` 补上 `internal/style`、依赖方向与"加/改一段终端输出"的约定。

- 面向 AI 协作者的项目约定 [`AGENTS.md`](AGENTS.md)（构建、结构、硬性规则、常见任务），
  以及 [`CLAUDE.md`](CLAUDE.md) 入口。
- 面向人类贡献者的 [`CONTRIBUTING.md`](CONTRIBUTING.md)：质量门、scratch HOME 验收流程、
  提交与合并请求要求。
- 本变更日志。
- 初始化 git 仓库（首个提交）。

### 现有能力（截至本版本已实现）

为免"第一个提交等于一次发布"造成误解，这里把当前已有的能力一次性列清；后续变更按上面的
小节增量记录。

- 身份级别：`none`（只写桌面项与图标）、`alias`（bwrap overlay 零拷贝改名，主力）、
  `redirect`（改名 ＋ L5 规则）。`argument` / `env` 经实测不成立，**故意不实现**。
- 子命令：`gen` / `install` / `reinstall` / `inspect` / `verify` / `remove` / `list` / `doctor` /
  `rules` / `config` / `version`。
- 三层配置：CLI > `profile.yml`（实例快照）> `rules.d/<app>.toml`（应用知识）>
  `config.toml`（本机环境）> 内置默认。
- 两段式 wrap：`twin gen` 写实例定义、`twin install <id>` 落盘（桌面项正文也在这一步生成，之后它
  就是你的）；`reinstall` 重放的是同一份定义。
- `/tmp` 策略、路径映射（`bind` 的 `源:目标[:ro|:rw|:dev][:try]` 写法，写在 `rules.d` 或实例定义里）、
  bwrap 透传区（lint 而非改写）。
- 纯 Go 图标管线（PNG/JPEG 解码、缩放、角标蒙版、5×7 点阵字体）；SVG 走外部工具三级降级。
- 宿主托盘覆盖表（`custom-icons`）的 read-modify-write ＋ 回读。
- 嵌套 user namespace 的"私有 bwrap 副本 ＋ 跳板"机制（Electron / Chromium 场景）。
- 退出码 3：身份已成立但还差一步必须由人执行（写托盘表 / 装 AppArmor profile）。

[Unreleased]: https://github.com/edwinhuish/twin/commits/main
