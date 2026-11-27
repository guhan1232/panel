// TerminalScreen.kt —— 服务器终端：WebSocket 连 /api/ws/terminal（Bearer 鉴权），行模式交互。
// PTY 输出为文本帧（做轻量 ANSI 清洗），输入按 wsMsg JSON 帧（{type:"input",data:"cmd\n"}）发送。
package cn.hanyuxin.panel.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import cn.hanyuxin.panel.data.Http
import cn.hanyuxin.panel.data.ServerInfo
import cn.hanyuxin.panel.data.ServerStore
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import okio.ByteString

/** 去除 ANSI 转义（CSI/OSC/其他单字符序列），保留可见文本。 */
private val ansiRegex = Regex("\u001B\\[[0-9;?]*[a-zA-Z]|\u001B\\][^\u0007]*\u0007|\u001B[@-Z\\\\-_]")

private fun cleanAnsi(s: String) = s.replace(ansiRegex, "").replace("\r", "")

/** 连接状态枚举：状态串由枚举派生，判断一律用枚举（原中文串比较 status=="已连接（本机）" 三处）。 */
private enum class ConnState { Connecting, Connected, Closed, Failed }

@Composable
fun TerminalScreen(server: ServerInfo) {
    val output = remember { mutableStateListOf<String>() } // 逐块输出（已清洗）
    var conn by remember { mutableStateOf(ConnState.Connecting) }
    var connMsg by remember { mutableStateOf("") } // Closed/Failed 的补充说明（exit 原因 / 失败原因）
    var input by remember { mutableStateOf("") }
    val history = remember { mutableStateListOf<String>() }
    var ws by remember { mutableStateOf<WebSocket?>(null) }
    val listState = rememberLazyListState()
    var notice by remember { mutableStateOf<Notice?>(null) }
    var reconnectKey by remember { mutableStateOf(0) } // 断开/失败后 +1 重建连接副作用

    // 状态显示串由枚举派生
    val statusText = when (conn) {
        ConnState.Connecting -> "连接中…"
        ConnState.Connected -> "已连接（本机）"
        ConnState.Closed -> if (connMsg.isBlank()) "已断开" else "已断开：$connMsg"
        ConnState.Failed -> "连接失败：${connMsg.ifBlank { "未知错误" }}"
    }
    val connected = conn == ConnState.Connected

    DisposableEffect(server.host, reconnectKey) {
        val token = ServerStore.token(server.host)
        val url = server.host.trimEnd('/') + "/api/ws/terminal?cols=110&rows=30"
        val req = Request.Builder().url(url)
            .header("Authorization", "Bearer $token")
            .header("Cookie", "wm_entrance=${server.entrance}")
            .build()
        val client: OkHttpClient = Http.clientFor(server, token)
            .newBuilder()
            .pingInterval(java.time.Duration.ofSeconds(30))
            .readTimeout(java.time.Duration.ofSeconds(0)) // WS 常连不超时
            .build()
        var closed = false
        // N25：输出列表上限——长会话不再无限增长（超 4000 块裁掉最旧 1000 块）
        val appendOut: (String) -> Unit = { s ->
            output.add(s)
            if (output.size > 4000) output.removeRange(0, 1000)
        }
        val socket = client.newWebSocket(req, object : WebSocketListener() {
            override fun onOpen(webSocket: WebSocket, response: Response) {
                conn = ConnState.Connected
                ws = webSocket
            }
            override fun onMessage(webSocket: WebSocket, text: String) {
                // JSON 帧（connected/exit）或 PTY 原始输出；N25：PTY 帧不以 { 开头时
                // 直接走输出分支，免去每帧一次 JSON 解析异常。
                // 残余风险（服务端协议约束，本轮保持现状）：PTY 输出恰好形如 {"type":"exit"}
                // （或 connected/idle）的合法 JSON 时会被误判为控制帧——输出被吞或误报断开；
                // 彻底修复需服务端为控制帧加显式前缀或独立帧类型字段。
                val t = if (text.startsWith("{")) runCatching {
                    val e = Http.json.parseToJsonElement(text).takeIf { it is kotlinx.serialization.json.JsonObject }
                    ((e as? kotlinx.serialization.json.JsonObject)?.get("type") as? kotlinx.serialization.json.JsonPrimitive)?.content
                }.getOrNull() else null
                when (t) {
                    "exit" -> {
                        val msg = (runCatching { Http.json.parseToJsonElement(text).jsonObject["data"] }.getOrNull() as? kotlinx.serialization.json.JsonPrimitive)?.content ?: "连接已断开"
                        conn = ConnState.Closed
                        connMsg = msg
                    }
                    "connected", "idle" -> {}
                    else -> appendOut(cleanAnsi(text))
                }
            }
            override fun onMessage(webSocket: WebSocket, bytes: ByteString) {
                appendOut(cleanAnsi(bytes.utf8()))
            }
            override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                if (!closed) { conn = ConnState.Failed; connMsg = t.message ?: "未知错误" }
            }
            override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                if (!closed) { conn = ConnState.Closed; connMsg = "" }
            }
        })
        ws = socket
        onDispose {
            closed = true
            runCatching { socket.close(1000, "bye") }
        }
    }

    fun send(cmd: String) {
        val w = ws
        // ws 为 null / 已关闭（send 返回 false）时提示「未连接」，且不入历史（原实现静默失败但历史照入）
        val ok = w != null && w.send(buildJsonObject {
            put("type", kotlinx.serialization.json.JsonPrimitive("input"))
            put("data", kotlinx.serialization.json.JsonPrimitive(cmd + "\n"))
        }.toString())
        if (!ok) {
            notice = Notice("未连接", isError = true)
            return
        }
        history.add(cmd)
        if (history.size > 50) history.removeRange(0, history.size - 50) // 上限 50，超过删最旧
    }

    PageScaffold(
        title = "终端",
        onBack = { Router.pop() },
        actions = {
            // 状态串保持浅色区；断开/失败态提供「重连」：reconnectKey 入 key 重建 DisposableEffect
            Text(statusText, fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
            if (conn == ConnState.Closed || conn == ConnState.Failed) {
                Spacer(Modifier.width(8.dp))
                OutlinedButton(
                    onClick = { reconnectKey++; conn = ConnState.Connecting; connMsg = "" },
                    contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                ) { Text("重连", fontSize = 12.sp) }
            }
        },
    ) {
        NoticeBar(notice, onDismiss = { notice = null })
        if (notice != null) Spacer(Modifier.height(8.dp))
        // 输出区换深色终端风（与 CodeBlock 一致视觉：0xFF16213A 底 + 0xFF9FE8C8 mono 文字）
        Box(
            Modifier.fillMaxWidth().weight(1f).background(Color(0xFF16213A), RoundedCornerShape(16.dp)).padding(10.dp),
        ) {
            LazyColumn(state = listState, modifier = Modifier.fillMaxSize()) {
                items(output) { chunk ->
                    Text(chunk, fontSize = 11.sp, fontFamily = FontFamily.Monospace, color = Color(0xFF9FE8C8))
                }
            }
        }
        androidx.compose.runtime.LaunchedEffect(output.size) {
            // scrollToItem 直达目标：原动画滚动在高频输出下互相打断
            if (output.isNotEmpty()) listState.scrollToItem(output.size - 1)
        }
        Spacer(Modifier.height(8.dp))
        if (history.isNotEmpty()) {
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp), modifier = Modifier.padding(bottom = 6.dp)) {
                history.takeLast(4).reversed().forEach { h ->
                    OutlinedButton(onClick = { send(h) }, enabled = connected,
                        contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 8.dp, vertical = 2.dp)) {
                        Text(h.take(16), fontSize = 11.sp, fontFamily = FontFamily.Monospace)
                    }
                }
            }
        }
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            OutlinedButton(
                enabled = connected,
                onClick = {
                    ws?.send(buildJsonObject {
                        put("type", kotlinx.serialization.json.JsonPrimitive("input"))
                        put("data", kotlinx.serialization.json.JsonPrimitive("\u0003"))
                    }.toString())
                },
                contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 12.dp, vertical = 6.dp),
            ) { Text("Ctrl+C", fontSize = 12.sp) }
            OutlinedTextField(
                value = input,
                onValueChange = { input = it },
                modifier = Modifier.weight(1f),
                placeholder = { Text("输入命令…", fontSize = 13.sp) },
                singleLine = true,
                textStyle = androidx.compose.ui.text.TextStyle(fontFamily = FontFamily.Monospace, fontSize = 13.sp),
                keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
                keyboardActions = KeyboardActions(onSend = { if (input.isNotBlank()) { send(input); input = "" } }),
            )
            TextButton(
                enabled = connected && input.isNotBlank(),
                onClick = {
                    send(input)
                    input = ""
                },
            ) { Text("执行") }
        }
    }
}
