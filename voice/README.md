# voice/ —— 语音识别 / 朗读 / 客户端(开发中)

设计稿:[`docs/voice-design.md`](../docs/voice-design.md)。本目录放**不属于网关**的那部分:本地模型和 Windows 客户端 `wowvoice`。
网关和 Lua 侧的改动(`/api/chat/say`、`/api/chat/party`、`player.say`、`player.party`)在网关仓库的正常位置,不在这里。

```
voice/
  README.md          本文件
  models/            本地模型的下载脚本和说明(模型文件本身不进仓库、不随包分发)
    fetch_models.py    下载并解压 VAD / SenseVoice / TTS 模型
    README.md
  client/            wowvoice 客户端(Python,第一版)
    README.md
    requirements.txt
    wowvoice/
      gateway.py       对网关 /api/chat/* 的最小 HTTP 客户端(仅标准库)
      config.py        wowvoice.yaml 的读取、默认值与校验
      cli.py           命令行 + 交互式聊天控制台(组队/私聊切换)
    wowvoice.yaml      随 exe 发布的默认配置
    tests/             单元测试和 CI 里的 exe 冒烟测试(用假网关)
```

## 状态

| 部分 | 状态 |
|---|---|
| 网关 `/api/chat/say`、`/api/chat/party` + Lua `player.say`/`player.party` | 已实现,待真实服务器联调 |
| `wowvoice.exe`(文字聊天控制台 + 配置文件)、CI 打包 | 已实现;单元测试在 Linux 上通过,exe 本身只在 CI 的 Windows 上冒烟测试,未在真实游戏里测过 |
| 模型下载脚本 | 已写,下载地址已核对可访问,脚本本身未实测 |
| 识别(VAD + SenseVoice)、热键、组队/私聊目标模式、朗读、音色预设 | 未开始,按设计稿 §13 的顺序做 |

## Windows 版下载

CI 会把 `voice/client` 打成单文件 `wowvoice.exe`,和配置文件 `wowvoice.yaml`、`使用说明.txt` 一起放进 `wowvoice-windows-x64.zip`:

- 每次推送(改动了 `voice/client`)或手动运行 **Voice client (Windows exe)** 工作流,都能在该次运行的 Artifacts 里下载;
- 打 `v*` tag 时会同时挂到同名 GitHub Release 上(带 `-` 的 tag 标为预发布)。

解压后编辑 `wowvoice.yaml`(填网关地址、密码、你的角色名),双击 `wowvoice.exe` 进入文字聊天控制台:
直接输入发到队伍,`/w 名字` 私聊某个 bot,`/p` 回队伍,`/who` 看队伍成员,`/quit` 退出。
当前版本只有文字;语音识别和朗读按设计稿后续加入。

## 联调第 1 步(不需要任何模型)

服务器和网关都起来、你的角色在线并且已经带 bot 组队后,在 Windows 上:

```
wowvoice.exe --url http://<网关地址>:<web 端口> --user admin --password <密码> --player 你的角色名 party
wowvoice.exe ... say "大家集合"
wowvoice.exe ... whisper 某个bot名 "你好"
```

(也可以不带参数,把这些写进 `wowvoice.yaml`;从源码运行用 `python -m wowvoice ...`。)

期望:游戏聊天框里出现一条你亲手发的小队/私聊消息(聊天插件如 WIM 也会照常处理),bot 像收到打字一样回复。
失败时接口会返回原因(玩家不在线、不在队伍、回显失败等),把返回文字和 worldserver 日志里的 `[LlmBridgeBot]` 行发给我。
