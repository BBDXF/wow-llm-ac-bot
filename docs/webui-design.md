# 控制台(Web UI)设计说明

整理自两轮界面改造的设计报告(布局与设置页、配色与对比度)。代码在 `internal/webui/static/`
(`index.html`、`app.css`、`app.js`,纯原生 JS,用 `go:embed` 打进网关,不依赖任何网络资源,局域网离线可用)。

## 1. 布局原则

- 整页固定为窗口大小,**页面本身不滚动**:顶栏和标签栏固定,每个视图里只有中间内容区(`.scroll`)滚动。
- 视图:交互记录、Gateway 日志、在线角色、常用指令、设置;顶栏右侧有主题开关和「关于」。
- 窄屏(≤860px)时设置页的子导航变成顶部横向滚动条;行网格在 ≤700px 改为单列友好的列宽。
- 深链:`#conversations`、`#settings`、`#settings/levels`、`#settings/params:<组名>` 等。用 `history.replaceState`
  写入,不会污染浏览器历史;手动改 hash 也能跳转。

## 2. 设置页结构

左侧子导航,**一次只显示一个分组**,右侧内容区滚动:

| 分组 | 说明 | 何时显示 |
|---|---|---|
| 基础配置 | 原有的 `config.yaml` 热字段表单 | 总是 |
| bot 等级分布 | 现状预览 + 重新分配按钮(`/api/levels`) | 一键镜像且有数据库 |
| 游戏参数(6 组 + 拍卖行) | 经验与成长、掉落与金币、怪物与刷新、副本与死亡、拍卖行、bot、服务器 | 一键镜像(`/api/gameparams`) |
| 拍卖行机器人 | 状态 + 立即上架/重读配置/清空(`/api/ahbot`) | 一键镜像 |
| 延后重启 | gateway / 游戏服务器延后重启与取消(`/api/restart`) | 一键镜像 |
| 完整配置(只读) | 全部配置,密钥打码 | 总是 |

条件分组靠对应面板的 `hidden` 属性决定:加载接口成功就取消 `hidden`,并调用 `syncSettingsNav()` 刷新子导航;
不支持的部署(接口返回的是页面而不是 JSON)面板保持隐藏。

### 游戏参数

- 后端在 `internal/gameparams`:白名单、分组、范围、说明;值写入 `/config/gameparams.env`,启动脚本在每次启动时读取。
- 前端按 `group` 分节渲染卡片:每行「名称 + 环境变量名 + 取值范围 + 说明 | 输入框 | 重置」;已保存的有标记,
  改了没保存的高亮,底部有吸底保存条(显示未保存项数、"重启游戏服务器后生效"、跳转「延后重启」)。
- 有未保存修改时切换标签不会清掉输入。
- 新增一个参数的步骤:① `internal/gameparams/gameparams.go` 的 `Params` 加一行;② `docker/allinone-entrypoint.sh`
  加对应的 `knob`(或布尔的 `ahb_bool`)行;测试 `TestEntrypointKnobsMatch` 会检查两边一致。**前端不用改**。

## 3. 「关于」

原生 `<dialog>`,键盘可达,Esc 或点遮罩关闭。内容:项目简介、三个仓库链接
(`wow-llm-ac-bot`、`AzerothCore-portable-builds`、`mod-llm-bridge`)、两个镜像名(纯文字)、
"仅供学习与研究、禁止商用,欢迎贡献和提改进意见"的声明,以及上游 AzerothCore / mod-playerbots 保留各自许可证的说明。

> 提醒:仓库目前没有 LICENSE 文件,"禁止商用"只是页面声明;上游代码(AGPL/GPL/MIT)的许可证不受它约束。

## 4. 配色与对比度

- **默认浅色**:页面底 `#f3f5f8`、卡片 `#fff`、正文 `#1a2332`、强调蓝 `#2256cd`,1px 边框加轻阴影。
- **深色**:页面底 `#0d1117`、卡片 `#171e29`、正文 `#e9eef6`、强调 `#8db1f7`。
- 全部颜色走 `app.css` 顶部的 CSS 变量(`:root` 为浅色,`:root[data-theme="dark"]` 覆盖);调色板区之外不应再有硬编码颜色。
- **对比度实测**(WCAG 2.x,57 对前景/背景 × 2 个主题):全部达标。正文与次要文字 ≥ 4.5:1,输入框边框和焦点框 ≥ 3:1,
  最紧的几对是 alert-amber 标题 4.69、日志 warn 4.86、提示文字 4.88。改色后请重测,不要凭肉眼。
- **主题开关**:顶栏三态(自动 / 浅色 / 深色),存 `localStorage['wow-llm-theme']`;`<head>` 里的内联脚本在首屏绘制前写
  `data-theme`,避免闪白;首次访问默认浅色;"自动"跟随系统并监听变化。
- 阶段徽标(收到/过滤/模型/回复/投递/错误/系统)、alert 提示框的配色同样走变量,两个主题下都满足上述对比度。

## 5. 交互记录的性能

- 一次交互是一个分组,**默认收起,点开才渲染明细**;模型决策里的"发给模型的消息"也是点开才生成。
- 记录很多时页面也不会卡;过滤(搜索、bot、渠道、类型)只对可见行生效。

## 6. 后端接口一览(控制台用到的)

| 接口 | 作用 | 条件 |
|---|---|---|
| `/api/config`(GET/POST)、`/api/config/full`、`/api/status`、`/api/events`、`/api/logs`、`/api/bots` | 配置热更新、完整配置(只读)、状态、交互记录、日志、已启用的 bot | 总是 |
| `/api/players`、`/api/say` | 在线真人角色、网页里让 bot 发言 | 视数据库/配置而定 |
| `/api/gameparams`(GET/POST) | 游戏参数 | 设了 `WOW_GAMEPARAMS` |
| `/api/levels`、`/api/levels/apply` | bot 等级分布预览/重新分配 | 一键镜像 + 数据库 |
| `/api/ahbot`、`/api/ahbot/{update,reload,empty}` | 拍卖行机器人状态与控制 | 设了 `WOW_AHBOT_GUID_FILE` + 控制台 |
| `/api/restart`、`/api/restart/cancel` | 延后重启 | 一键镜像 |
| `/api/botnames`、`/api/botnames/apply` | 随机 bot 改名 | 数据库 |

非一键镜像调用这些接口会拿到页面而不是 JSON,前端据此隐藏对应面板。

## 7. 已知不确定项

- 系统字体栈:不加载外部字体,三个平台的中文渲染有差异,对比度不受影响。
- 半透明的"soft"变量叠在不同底色上,合成值有不到 0.3:1 的浮动。
- Firefox 的原生滚动条依赖 `color-scheme` 自适应,没有实测。
- 设置页子导航很长时,420px 宽度下的头部高度没有逐屏复测。
- 前端改动只做过无头浏览器截图和脚本探针检查,没有在真实游戏服务器连接下长期使用过。
