# wowvoice 客户端

按 [`docs/voice-design.md`](../../docs/voice-design.md) 实现。当前只有第 1 步需要的最小部分:

- `wowvoice/gateway.py`:对网关 `/api/chat/say`、`/api/chat/party` 的 HTTP 客户端(仅标准库,Python 3.8+)。
- `wowvoice/config.py` + `wowvoice.yaml`:配置文件的读取、默认值和校验(未知项会报错,避免拼错)。
- `wowvoice/cli.py`:命令行和交互式聊天控制台(`/w`、`/p`、`/who`),在**没有任何模型**的情况下联调「以玩家身份说话 + 回显到游戏聊天框 + bot 回复」这条链路。
- Windows 单文件 exe 由 CI 构建(`.github/workflows/voice-client.yml`),本地开发:`pip install -r requirements.txt && python -m unittest discover -s tests`。

后续按设计稿加:VAD + SenseVoice 识别、全局热键与组队/私聊目标模式、朗读与音色预设、托盘和迷你悬浮条。
没有自己的聊天窗口和聊天记录:聊天显示全部交给游戏 UI(推荐配合 WIM,见 `docs/client-and-addons.md`)。

用法见 [`../README.md`](../README.md) 的「联调第 1 步」。
