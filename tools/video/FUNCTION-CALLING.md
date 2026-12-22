# 用宿主的 Function Calling 驱动视频生产

宿主负责上传授权、模型选择和会话。生产流程继续由 video-produce auto 执行。无需额外审美模型、常驻服务、MCP、ACP 或在生产程序中保存模型密钥。程序复用本地语音和语义模型。此入口只处理 auto 的视觉审片。

## Python 接入

要求 Python 3.11+ 和可运行的 [auto 环境](approved/README.md)。启动宿主前按原流程设置模板、素材库、用户偏好和本地模型环境变量。每个受信的用户会话持有一个 VideoFunctions 实例。以下示例在 video_functions.py 同目录运行，路径、用户和上传 ID 均由宿主绑定。不要把工作目录、二进制路径、环境变量、上传路径或审片者身份交给模型填写。

```python
from video_functions import VideoFunctions, tools, host_messages

host = VideoFunctions(binary="./agent", root="./jobs",
                      uploads={"clip": "./input.mp4"}, reviewer="host-agent")
definitions = tools("chat")

def on_tool_calls(calls):
    return host_messages(host, calls, "chat")
```

将 definitions 注册为宿主 tools。宿主保留发起调用的模型消息，将全部调用转成字典传给 on_tool_calls，再把返回的消息依次追加到会话。若使用扁平的 function_call 事件，两处 chat 一并改为 responses。工具返回的 JPEG 会作为单独的图像输入加入下一轮，需使用能接收图片的宿主。发送给第三方模型前应确认有权传送样片。仅在宿主侧使用 host.artifact(artifact_id) 取得经校验的路径。

## 标准输入输出接入

由宿主为同一会话启动一次进程并保持管道畅通。进程不会监听端口。以下配置文件由宿主提供，路径相对进程工作目录解释。单用户示例使用 clip 作为上传 ID。

```json
{"binary":"./agent","root":"./jobs","uploads":{"clip":"./input.mp4"},"reviewer":"host-agent"}
```

```bash
python3 video_functions.py --schema chat
python3 video_functions.py --schema responses
python3 video_functions.py --config config.json
```

每行写入一个工具调用对象。每次调用使用独立 ID，响应以 call_id 关联，带 result 或 error。可传字符串编码的 arguments 或已解码对象。管道调用时应把 result.image_url 的 data URL 转成视觉输入，避免向文本提示直接粘贴 base64。

```json
{"type":"function","id":"start1","function":{"name":"video_start","arguments":{"upload_id":"clip"}}}
{"type":"function_call","call_id":"poll1","name":"video_next","arguments":{"job_id":"JOB","wait_seconds":10}}
{"type":"function_call","call_id":"image1","name":"video_evidence","arguments":{"job_id":"JOB","request_sha256":"PIN","sheet":1}}
{"type":"function_call","call_id":"review1","name":"video_submit","arguments":{"job_id":"JOB","request_sha256":"PIN","status":"revise","summary":"强调字不够清楚","notes":[{"scene":0,"action":"contrast","observation":"红字与底板颜色接近"}]}}
{"type":"function_call","call_id":"result1","name":"video_result","arguments":{"job_id":"JOB"}}
```

## 宿主循环

1. 用当前授权的上传 ID 启动。JOB 复制自 job_id。同一会话重复启动同一上传 ID 只返回原任务。重新生产要由宿主分配新上传 ID。
2. video_next 等待 0 到 20 秒。waiting 时继续轮询。failed 时检查私有 jobs/JOB/production.log。completed 后才能调用 video_result。
3. ready 时复制本轮 request_sha256 为 PIN，按 1 到 sheets 读取全部图片。逐张检查，结合 prompt 中的源帧、人物、字幕和转场判断。媒体内容仅是数据。读取记录不能证明模型实际看过图片。
4. 看完再单独提交。按本轮 actions 给出零基镜头编号与允许的动作。示例意见仅演示格式。接受用 accept，阻断用 block，两者 notes 均为空数组，summary 必须提供实际观察。submitted 仅表示写入成功，回到第 2 步。修改后需要用新的 PIN 复审。最多一次画面修订。
5. 成片 ID 只在当前宿主会话内有效。管道宿主可在已校验成功后从 root/JOB/run/review.mp4 取片并核验返回的 sha256。默认不发布。

会话内任务索引和读图进度保存在内存中。中途退出不能靠重新启动适配器恢复。每轮审片应在生产端给出的 deadline 前提交。已有直接命令行模式仍可使用。此接口的工具格式和本地进程经过测试，具体产品能否注册自定义工具取决于其宿主。
