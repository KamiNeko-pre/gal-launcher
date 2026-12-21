<div align="center">

<img src="docs/assets/appicon-readme.png" alt="Gal Launcher" width="88">

<h1>✨ Gal Launcher</h1>

<p>
  <strong>把散落在硬盘里的视觉小说，整理成一个想再次打开的书架。</strong>
  <br>
  <sub>A lightweight, local-first launcher for your visual novel library on Windows.</sub>
</p>

<p>
  <a href="https://github.com/KamiNeko-pre/gal-launcher/releases/latest"><img alt="Release" src="https://img.shields.io/github/v/release/KamiNeko-pre/gal-launcher?style=flat-square&color=4a6684&label=release"></a>
  <img alt="Windows 10/11 x64" src="https://img.shields.io/badge/Windows-10%20%2F%2011%20x64-526e8a?style=flat-square">
  <img alt="约 9.8 MB 绿色便携" src="https://img.shields.io/badge/size-~9.8%20MB%20%E7%BB%BF%E8%89%B2%E4%BE%BF%E6%90%BA-5b748f?style=flat-square">
  <img alt="Go · Wails · React" src="https://img.shields.io/badge/stack-Go%20%C2%B7%20Wails%20%C2%B7%20React-5b748f?style=flat-square">
  <a href="LICENSE"><img alt="MIT License" src="https://img.shields.io/badge/license-MIT-5c6d7e?style=flat-square"></a>
</p>

<p>
  <a href="https://github.com/KamiNeko-pre/gal-launcher/releases/tag/v2.0.0"><strong>⬇️ 下载 v2.0.0</strong></a> &nbsp;·&nbsp;
  <a href="#features">核心功能</a> &nbsp;·&nbsp;
  <a href="#themes">六套主题</a> &nbsp;·&nbsp;
  <a href="#quick-start">快速开始</a> &nbsp;·&nbsp;
  <a href="#faq">常见问题</a>
</p>

<img src="docs/assets/screenshots/v2-hero-cinema.webp" alt="Gal Launcher 主界面 · Cinema 主题" width="920">

</div>

> [!NOTE]
> Gal Launcher 只管理你已经安装在本地的游戏，不提供游戏本体、下载资源、破解、补丁或 DRM 绕过工具。

<table>
<tr>
<td width="33%" valign="top">

**📦 轻量单文件**

压缩包约 9.8 MB，解压后就是一个约 21 MB 的 `Gal-Launcher.exe`。基于 Go + Wails，免安装，打开快、后台挂着也不占内存。

</td>
<td width="33%" valign="top">

**🔒 纯本地存储**

数据全部保存在本地 SQLite 里，不需要账号。误删的作品会先进 30 天回收站；v0.4.0 老用户首次启动可一键无损迁移。

</td>
<td width="33%" valign="top">

**🌐 国内直连可用**

转区、超分、翻译工具均内置国内镜像下载兜底；作品资料、封面与发现页也优先走国内稳定线路，不开代理也能正常用。

</td>
</tr>
</table>

## <a id="features"></a>✨ 核心功能

### 🖼️ 封面、主视觉与构图调整

默认顺着原图比例完整展示横版主视觉，尽量不裁切人物也不拉伸变形。如果某张图留白较多，可以在换图面板里按作品单独切到「铺满画框」，直接拖动焦点或套用「偏左 / 居中 / 偏右 / 偏上防切头」预设，调整结果会在六套主题中同步生效。

搜图面板会并排列出 Steam、官网、量子ACG 等多个来源的横版候选图，标明分辨率、画幅类型（标准横图 / 超宽条幅）与来源，也可以直接选用本地图片。

<p align="center">
  <img src="docs/assets/screenshots/v2-feature-framing.webp" alt="选择封面与主视觉：构图调整与多来源横版候选" width="920">
  <br>
  <sub>《魔法使之夜》封面与主视觉面板：支持完整展示 / 铺满画框切换、焦点拖动及多来源候选图筛选</sub>
</p>

### 🙈 隐私防护

<table>
<tr>
<td width="50%" valign="top">

**🌫️ 分级遮挡**

支持「仅模糊 R18」「模糊全部封面」「隐藏 R18」三档模式，可叠加「悬停临时显示」，鼠标移开后自动恢复模糊。

</td>
<td width="50%" valign="top">

**⌨️ 老板键与单作打码**

按 <kbd>Ctrl</kbd> + <kbd>Shift</kbd> + <kbd>P</kbd> 可一键全库模糊并锁定预览，再按恢复；即使全局隐私关闭，也能在任意作品的详情侧栏单独开启「手动模糊封面」（横竖图一起生效）。

</td>
</tr>
</table>

<p align="center">
  <img src="docs/assets/screenshots/v2-feature-privacy.webp" alt="老板键开启后的全库模糊效果" width="920">
  <br>
  <sub>老板键开启效果：主视觉与封面列表同步模糊，点击左下角状态栏即可恢复</sub>
</p>

### 📂 导入、存档备份与通关封存

<table>
<tr>
<td width="50%" valign="top">

**🎮 多种入库方式**

- 支持拖入或选择 `exe` / `bat` / `cmd` / `lnk`，以及 **ISO 光盘镜像**（启动时自动挂载，关游戏后自动卸载）
- 支持选定总目录批量扫描，可设扫描深度，自动去重并跳过补丁、语音包、原声集等干扰目录
- 支持同步 Steam 上的视觉小说和游玩时长；还没下载的作品可以先放进「想玩」清单，装好后一键绑定

</td>
<td width="50%" valign="top">

**💾 存档与空间管理**

- 自动探测常见 Galgame 引擎和系统目录里的存档，支持写备注分版本备份和还原
- 支持整库打包为 ZIP 导出 / 恢复，也支持可选的 WebDAV 云同步
- 通关后可以一键 **封存**：安全锁好最终存档、放心卸载本体腾空间，书架记录和游玩时长都会留着，之后随时可重新绑定解封

</td>
</tr>
</table>

移出书架的作品会先放进 30 天回收站，恢复后回到原来的位置；正在运行中的游戏不会被误删。

### 🛠️ 工具联动与作品详情

<table>
<tr>
<td width="33%" valign="top">

**🌏 Locale Emulator · 转区**

按作品独立配置日语环境启动，不用改系统区域。

</td>
<td width="33%" valign="top">

**✨ Magpie · 画面超分**

内置轻量 / 均衡 / 高清 / 4K 四档预设，按显卡档次分级推荐，选过一次自动记住。

</td>
<td width="33%" valign="top">

**🔤 LunaTranslator · 实时翻译**

支持快捷启动联动，还能把 VNDB 角色名一键导出为翻译词典。

</td>
</tr>
</table>

三个工具都支持在应用内一键下载（内置国内镜像兜底），本机已经装好的直接关联现有程序就行。这些开关集中在作品的详情侧栏里，同一页还能查看 Bangumi 评分、写个人评分（支持小数）和短评，或者手动修正游玩时长。

<p align="center">
  <img src="docs/assets/screenshots/v2-feature-detail.webp" alt="作品详情侧栏：工具开关、游玩时长与个人评分" width="920">
  <br>
  <sub>《魔法使之夜》详情侧栏：集成转区、超分（均衡推荐）、LunaTranslator、角色词典导出、手动模糊封面，以及时长修正、个人评分短评与 Bangumi 评分</sub>
</p>

### 📊 游玩统计、发现页与快捷操作

<table>
<tr>
<td width="50%" valign="top"><img src="docs/assets/screenshots/v2-feature-stats.webp" alt="年度游玩统计与打卡热力图"><br><strong>年度游玩统计</strong>：汇总年度总时长、活跃天数、打卡热力图、月度趋势、24 小时时段分布及作品 / 社团排行。</td>
<td width="50%" valign="top"><img src="docs/assets/screenshots/v2-feature-discover.webp" alt="发现页 · Bangumi 高分榜"><br><strong>发现页</strong>：可在月幕 Galgame、Bangumi、VNDB 之间切换，按「近期新作 / 高分榜 / 官中」浏览，看中的直接加入想玩清单。</td>
</tr>
</table>

| 操作 | 作用 |
| --- | --- |
| <kbd>Ctrl</kbd> + <kbd>K</kbd> | 打开命令面板，快速搜作品或执行常用操作 |
| <kbd>/</kbd> | 直接聚焦搜索框 |
| <kbd>Ctrl</kbd> + <kbd>Shift</kbd> + <kbd>P</kbd> | 切换老板键全库隐私模糊 |
| 手柄 | 全屏浏览书架、切换作品并启动游戏 |

## <a id="themes"></a>🎨 六套主题

每套主题都有独立的页面布局、导航方式和收藏视图，切换主题时调整好的作品构图会同步保留。字体随程序内置，不依赖外网。

<table>
<tr>
<td width="50%" valign="top"><img src="docs/assets/screenshots/v2-hero-cinema.webp" alt="Cinema 主题"><br><strong>Cinema</strong> · 全屏剧照主视觉搭配底部封面胶片</td>
<td width="50%" valign="top"><img src="docs/assets/screenshots/v2-theme-editorial.webp" alt="Editorial 主题"><br><strong>Editorial</strong> · 杂志对开内页、刊头工具栏与分页目录条</td>
</tr>
<tr>
<td width="50%" valign="top"><img src="docs/assets/screenshots/v2-theme-arcade.webp" alt="Arcade 主题"><br><strong>Arcade</strong> · 街机柜外壳、CRT 舞台与底部卡带槽</td>
<td width="50%" valign="top"><img src="docs/assets/screenshots/v2-theme-atelier.webp" alt="Atelier 主题"><br><strong>Atelier</strong> · 手账桌面、横向照片主卡、便签资料与相册条</td>
</tr>
<tr>
<td width="50%" valign="top"><img src="docs/assets/screenshots/v2-theme-lumen-shelf.webp" alt="Lumen Shelf 主题"><br><strong>Lumen Shelf</strong> · 明亮索引书架、左右切换主卡与编号索引栏</td>
<td width="50%" valign="top"><img src="docs/assets/screenshots/v2-theme-aurora.webp" alt="Aurora 主题"><br><strong>Aurora</strong> · 柔光宽幅剧照舞台、统计卡与续读列表</td>
</tr>
</table>

## ⚖️ 对比

| | Gal Launcher | Playnite | Steam | 文件夹手动管理 |
| --- | :---: | :---: | :---: | :---: |
| 视觉小说资料源（VNDB / Bangumi / 月幕 / GalgameWiki） | 内置 | 需扩展 | — | — |
| 横版原画搜图与单部构图调整 | 内置 | 可手动换图 | — | — |
| 转区 / 超分 / 翻译按游戏联动 | 内置 | 需自行配置 | — | 手动 |
| ISO 自动挂载、存档备份、通关封存 | 内置 | 未内置 | 云存档（仅 Steam 游戏） | 手动 |
| 封面隐私模糊与老板键 | 内置 | 未内置 | — | — |
| 多平台游戏库（Epic / GOG 等） | 仅 Steam 导入 | 强项 | 仅 Steam | — |
| 数据位置 | 本地 SQLite | 本地 | 账号云端 | 本地 |
| 开源协议 | MIT | MIT | 否 | — |

如果你的游戏库横跨 Steam、Epic、GOG 等多个平台，Playnite 更适合作为全平台启动器；Gal Launcher 则专注于本地视觉小说管理与相关辅助工具集成。

## <a id="quick-start"></a>⚡ 快速开始

1. 前往 [Releases](https://github.com/KamiNeko-pre/gal-launcher/releases/tag/v2.0.0) 下载 `Gal-Launcher-2.0.0-win-x64.zip`
2. 解压到任意文件夹
3. 双击运行 `Gal-Launcher.exe`，拖入游戏启动文件或选择总目录批量扫描即可开始使用

> [!TIP]
> **从 v0.4.0 升级**：v2 使用独立数据目录，不会覆盖旧版本数据。首次启动时按提示一键迁移，就能把原来的游戏库、封面、书架分类和游玩记录全部带过来。

## <a id="faq"></a>❓ 常见问题

<details>
<summary><strong>打开后白屏，或提示缺少 WebView2？</strong></summary>

Gal Launcher 使用系统自带的 Microsoft Edge WebView2 渲染界面。Windows 10 / 11 通常已经预装；如果精简系统缺失该组件，首次启动时会提示自动安装。

</details>

<details>
<summary><strong>Windows 提示「未知发布者」或 SmartScreen 拦截？</strong></summary>

当前版本没有代码签名证书。确认安装包来自本仓库 Releases 后，点击「更多信息」→「仍要运行」即可。

</details>

<details>
<summary><strong>在国内需要代理吗？</strong></summary>

一般不需要。工具下载、作品资料、封面搜图与发现页都会优先走国内可直连线路。

</details>

<details>
<summary><strong>资料和封面来源有哪些？</strong></summary>

| 类型 | 来源 |
| --- | --- |
| 作品资料 | VNDB、月幕 Galgame、Bangumi（含评分与评价人数）、Steam、GalgameWiki、DLsite、社区信息 |
| 封面与横版图 | VNDB、月幕 Galgame、Bangumi、Steam、CnGal 资料站、DLsite、2DFan、量子 |
| 可选（自备 Key 或地址） | SteamGridDB、IGDB、网页搜索（Brave / Google CSE）、自建封面网关 |
| 本地 | 用户手动选择的图片 |

更多说明见 [数据来源](docs/DATA_SOURCES.md)。

</details>

## 💻 参与开发

<details>
<summary><strong>从源码构建</strong></summary>

技术栈：Go 1.25 · Wails v2.13 · React 19 · TypeScript 5.9 · Vite 7 · Zustand · 纯 Go SQLite（`modernc.org/sqlite`）

环境要求：Windows 10 / 11 x64、Go 1.25+、Node.js 22+、Wails CLI v2

```powershell
go install github.com/wailsapp/wails/v2/cmd/wails@latest

cd frontend
npm ci
cd ..

wails dev      # 开发模式（前端热更新）
wails build    # 编译输出至 build/bin/
```

测试：根目录运行 `go test ./...`，`frontend` 目录运行 `npm test`。

提交 Issue 或 PR 时，请勿上传游戏文件、下载的封面图、个人库数据或本地缓存。

</details>

---

<div align="center">

[MIT License](LICENSE) · [Releases](https://github.com/KamiNeko-pre/gal-launcher/releases) · [Issues](https://github.com/KamiNeko-pre/gal-launcher/issues) · [安全策略](SECURITY.md) · [行为准则](CODE_OF_CONDUCT.md)

<sub>如果 Gal Launcher 帮到了你，欢迎点个 Star ⭐</sub>

</div>
