# Design

vscroxy 的设计稿，用 [Elyx](https://elyx.design/docs) 画。`.elyx` 是纯文本：在 Elyx 里打开这个文件夹，或者用命令行渲染。

稿子照应用现在的样子画。**Go 代码是标准**：两边不一样时，以 Go 画出来的为准。新页面反过来，先在 `screens/` 里用现有组件画，再写代码。

按钮用图标加文字，或只用图标。只有弹窗底部回答当前问题的按钮（如“取消”“不保存”“保存”）只用文字。

## 从哪里看起

| 想看什么 | 打开 |
| --- | --- |
| 全部颜色、字号、间距、圆角、阴影 | `boards/tokens.elyx` |
| 做一件事该用哪个组件 | `boards/usage.elyx` |
| 每种组件和它的每个状态 | `boards/components.elyx` |
| 相近的细节放在一起比：嵌套圆角、悬停、选中、焦点、拖动线 | `boards/details.elyx` |
| 英文长文案怎么换行、省略 | `boards/longText.elyx` |
| 栏宽、内边距、分隔线、窄窗口怎么变 | `layouts/` |
| 完整页面 | `screens/` |

## 目录

- `tokens/`：`colors.elyx` 是浅色，`colors.dark.elyx` 是深色，`sizes.elyx` 是尺寸和字体。对应 `internal/uikit` 的 `theme.go`、`tokens.go`、`sizes.go`。
- `controls/`：单个控件，一个文件一种，每个状态是一个 `export`，如 `button.elyx` 里的 `primary-hover`。
- `blocks/`：由控件拼成的部分，如菜单、弹窗、侧栏、抓包列表。
- `layouts/`：在真实页面上标尺寸。蓝色是尺寸和内边距，红色是分隔线。
- `screens/`：抓包、请求编辑器、设置、主机方案、规则、确认弹窗，一个文件一页，每种情况一个 `export`。
- `boards/`：总览页，只引用上面的组件，不另画。
- `resources/`：Lucide 图标、Geist 字体（都带许可证），`marks/` 是应用自己画的小图形。

组件只引用 token，页面只引用组件，所以改一个 token，用到它的地方都会变。圆环、箭头这类只出现一次的尺寸直接写数字。

## 渲染

```bash
npm install --global @elyx-design/cli   # 需要 Node 24 或更新
cd design
elyx diagnostics
elyx render boards/components.elyx --ref actions --no-annotations --scale 2 --output /tmp/actions.png
elyx render screens/capture.elyx --ref capture --no-annotations --scale 2 --context appearance=dark --output /tmp/capture-dark.png
```

`--ref` 是文件里 `export` 的名字。导出的 PNG 会过期，不要提交。

## 代码改了以后

1. 导出真实组件，浅色深色都有，约 30 秒：

   ```bash
   VSCROXY_GALLERY_OUT=/tmp/gallery go test ./internal/gallery -run '^TestGallerySnapshots$' -count=1
   ```

2. 改了颜色或尺寸，改 `tokens/` 里同名的那一项。`go test ./internal/uikit -run TestDesign` 会逐项比对，数值不同、少一项或多一项都会报错。改了组件，改 `controls/` 或 `blocks/` 里对应的文件，对应关系见下面的表。
3. 组件多了一个状态，就加一个 `export 名字-状态`，并在 `boards/components.elyx` 里放一个实例。多了一种组件，还要在 `boards/usage.elyx` 里写清什么时候用它、到哪里该换别的。
4. 渲染改过的组件，和 `/tmp/gallery` 里的图并排放大看，浅色深色都看，再跑 `elyx diagnostics`。

## 稿子和代码的名字

大多数文件和 Go 组件同名，如 `blocks/propertyRow.elyx` 对应 `PropertyRow`。几个组件长得一样，或总是一起出现时，画在一个文件里：

| 稿子 | Go |
| --- | --- |
| `controls/button.elyx` | `PrimaryButton`、`SecondaryButton`、`CompactButton`、`LinkButton`、`DestructiveButton` |
| `controls/quietButton.elyx` | `ToolbarButton`、`IconButton`、`RowIconButton`、`MoreMenu`、`FooterButton`、`ModeSwitch`、`ChipButton`、`RowButton`、`ToolbarSelect`、`CompactToolbarSelect`；`row-warning` 是请求名那一行的 `unresolvedVariables` |
| `controls/toggle.elyx` | `Checkbox`、`OutlineCheckbox`、`Radio`、`CompactRadio`、`Switch` |
| `controls/field.elyx` | `Input`、`Select`、`Combobox`、`SearchField`、`NumberField`、`TextArea` |
| `controls/tab.elyx` | `Tabs`，数字、颜色和圆点写在 `Tab` 里 |
| `controls/mark.elyx` | `Badge`、`StatusPill`、`MethodLabel`、`Spinner`、`ProgressBar` |
| `blocks/formRow.elyx` | `FormRow`、`FormGroup`、`InputActionRow`、`TextActionRow`、`FindField` |
| `blocks/settingsCard.elyx` | `SettingsCard`、`SettingsCardRow`、`SettingsCardBlock` |
| `blocks/palette.elyx` | `ModalFlush` 里的命令面板、`QuickPick` |
| `blocks/hoverCard.elyx` | `CardTip`、`DetailTip` |
| `blocks/updateDialog.elyx` | `InkCat`、`Iridescence` |

## 画的时候要知道

- 英文同一段字，Elyx 和应用的宽度会差 0–4 点，中文一致。这是字形取整造成的，不用调字距。
- 标签里的中文，Elyx 比应用低半点，英文高半点。图标和文字齐不齐，以应用为准。
- Elyx 会把一行中文多算 1 点，13 号中文用 `line-heights.body-chinese`，算出来才是应用的 20。
- Elyx 的阴影模糊值是 `tokens.go` 里的一半。
- 深色里的透明底色要在 `colors.dark.elyx` 里重写一遍，不会自动跟着正文色变。
- 预览标签在应用里是斜体，Geist 没有斜体文件，这里画成正体。
- 更新弹窗里的猫在应用里有波纹、注入的墨水和结束时的彩光，静态稿画成平的水面。
- macOS 上应用用系统字体，这里一律用 Geist。
