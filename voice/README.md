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
      cli.py           命令行:列队伍成员、以玩家身份发一句话(联调用)
```

## 状态

| 部分 | 状态 |
|---|---|
| 网关 `/api/chat/say`、`/api/chat/party` + Lua `player.say`/`player.party` | 已实现,待真实服务器联调 |
| `wowvoice/gateway.py`、`cli.py` | 已实现(用来联调上面两项),未在 Windows 上实测 |
| 模型下载脚本 | 已写,下载地址已核对可访问,脚本本身未实测 |
| 识别(VAD + SenseVoice)、热键、组队/私聊目标模式、朗读、音色预设 | 未开始,按设计稿 §13 的顺序做 |

## 联调第 1 步(不需要任何模型)

服务器和网关都起来、你的角色在线并且已经带 bot 组队后,在 Windows 上:

```
cd voice\client
python -m wowvoice.cli --url http://<网关地址>:<web 端口> --user admin --password <密码> party  --player 你的角色名
python -m wowvoice.cli --url ...                                                    say    --player 你的角色名 "大家集合"
python -m wowvoice.cli --url ...                                                    whisper --player 你的角色名 --bot 某个bot名 "你好"
```

期望:游戏聊天框里出现一条你亲手发的小队/私聊消息(聊天插件如 WIM 也会照常处理),bot 像收到打字一样回复。
失败时接口会返回原因(玩家不在线、不在队伍、回显失败等),把返回文字和 worldserver 日志里的 `[LlmBridgeBot]` 行发给我。
