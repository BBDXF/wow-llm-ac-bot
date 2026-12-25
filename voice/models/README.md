# 本地模型

**模型不随仓库、不随一键镜像分发**(体积大,且各模型的许可证与再分发条件没有逐个核实),首次使用时由脚本下载到本目录。
下载后的文件夹已被 `.gitignore` 忽略。

```
python fetch_models.py            # 识别(VAD + SenseVoice int8)
python fetch_models.py --tts      # 再加朗读模型(默认 aishell3)
python fetch_models.py --tts --tts-model fanchen-C
```

| 名称 | 用途 | 大小(下载) | 来源 |
|---|---|---|---|
| `silero_vad.onnx` | 语音活动检测,静音时不跑识别 | 约 0.6 MB | sherpa-onnx `asr-models` release |
| `sherpa-onnx-sense-voice-zh-en-ja-ko-yue-int8-2024-07-17` | 中文识别(SenseVoice-small int8) | 约 163 MB | sherpa-onnx `asr-models` release |
| `vits-icefall-zh-aishell3` | 朗读,174 个说话人,小而快,8 kHz 音质偏低 | 约 32 MB | sherpa-onnx `tts-models` release |
| `vits-zh-hf-fanchen-C` | 朗读,187 个说话人,音质更好,更重 | 约 119 MB | sherpa-onnx `tts-models` release |

- 下载地址都来自 [sherpa-onnx 官方文档](https://k2-fsa.github.io/sherpa/onnx/)(2026-12 核对过可访问)。
- 不要下载名字里没有 `int8` 的 SenseVoice 包(约 1 GB,含 fp32 与测试音频)。
- 说话人 ID 与男/女的对应关系需要试听才知道,见设计稿 §5.2;默认的 20 个音色预设还没挑。
