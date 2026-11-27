// NodeScreens.kt —— 多机管理（设备总控中心）与单机管理（远程设备操作）：
// ① MultiDeviceScreen：在线/离线汇总（最近上报 5 分钟内=在线）+ 设备卡列表 + 全员批量执行
// ② NodeDetailScreen：设备信息卡 + 快捷命令宫格（系统信息/磁盘/内存/网络/进程）+ 自由 shell + 终端输出块 + 命令历史回填
package cn.hanyuxin.panel.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Devices
import androidx.compose.material.icons.outlined.Memory
import androidx.compose.material.icons.outlined.PlayCircle
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.RestartAlt
import androidx.compose.material.icons.outlined.Storage
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material.icons.outlined.Language
import androidx.compose.material.icons.outlined.Info
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import cn.hanyuxin.panel.data.Api
import cn.hanyuxin.panel.data.NodeItem
import cn.hanyuxin.panel.data.UnauthorizedException
import cn.hanyuxin.panel.data.ServerInfo
import cn.hanyuxin.panel.data.clientFor
import kotlinx.coroutines.launch
import java.time.Duration
import java.time.LocalDateTime
import java.time.format.DateTimeFormatter

// ---- 在线判定 ----

private val SEEN_FORMATS = listOf(
    "yyyy-MM-dd HH:mm:ss",
    "yyyy-MM-dd'T'HH:mm:ss",
    "yyyy-MM-dd HH:mm",
)

/** 最近上报 5 分钟内视为在线；无法解析或未上报视为离线。 */
private fun isNodeOnline(n: NodeItem): Boolean {
    if (n.last_seen.isBlank()) return false
    val t = n.last_seen.trim().take(19)
    for (f in SEEN_FORMATS) {
        try {
            val seen = LocalDateTime.parse(t, DateTimeFormatter.ofPattern(f))
            return Duration.between(seen, LocalDateTime.now()).abs() < Duration.ofMinutes(5)
        } catch (_: Exception) { /* 尝试下一种格式 */ }
    }
    return false
}

private fun seenLabel(n: NodeItem): String =
    if (n.last_seen.isBlank()) "从未上报" else "最近上报 " + n.last_seen.trim().take(19)

/** 执行失败文案：连接超时（网关读超时）单独提示——脚本可能仍在节点上执行，防止盲目重试破坏性脚本。 */
private fun execFailText(e: Exception): String =
    if (e is java.net.SocketTimeoutException)
        "连接超时：脚本可能仍在节点上执行，请稍后在节点上核对结果，勿盲目重试破坏性脚本"
    else "执行失败: ${e.message}"

// ============ 多机管理（总览） ============

@Composable
fun MultiDeviceScreen(server: ServerInfo) {
    val scope = rememberCoroutineScope()
    var nodes by remember { mutableStateOf<List<NodeItem>?>(null) }
    var reload by remember { mutableIntStateOf(0) }
    var err by remember { mutableStateOf<String?>(null) }
    var batchOpen by remember { mutableStateOf(false) }

    LaunchedEffect(server.host, reload) {
        apiGuard(onError = { err = it.message }) { Api.nodes(clientFor(server)) }?.let { nodes = it }
    }

    val list = nodes
    val online = list?.count { isNodeOnline(it) } ?: 0

    Column(Modifier.fillMaxSize().background(MaterialTheme.colorScheme.background)) {
        PageHeader("多机管理", "节点设备集中管控") {
            IconButton(onClick = { reload++ }) { Icon(Icons.Outlined.Refresh, "刷新", tint = MaterialTheme.colorScheme.onSurfaceVariant) }
        }
        ErrorBanner(err)
        LazyColumn(
            Modifier.fillMaxSize(),
            verticalArrangement = Arrangement.spacedBy(10.dp),
            contentPadding = androidx.compose.foundation.layout.PaddingValues(start = 14.dp, end = 14.dp, bottom = 20.dp),
        ) {
            // 汇总卡（资产总览式）
            item("summary") {
                Box(
                    Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(18.dp))
                        .background(BankHeroBrush)
                        .padding(16.dp),
                ) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Box(
                            Modifier
                                .size(40.dp)
                                .background(Color.White.copy(alpha = 0.20f), RoundedCornerShape(12.dp)),
                            contentAlignment = Alignment.Center,
                        ) {
                            Icon(Icons.Outlined.Devices, null, tint = Color.White, modifier = Modifier.size(22.dp))
                        }
                        Spacer(Modifier.width(12.dp))
                        Column(Modifier.weight(1f)) {
                            Text("设备集群", color = Color.White, fontSize = 15.sp, fontWeight = FontWeight.Bold)
                            Text(
                                "共 ${list?.size ?: 0} 台节点设备",
                                color = Color.White.copy(alpha = 0.80f), fontSize = 11.sp,
                            )
                        }
                        Text(
                            "$online 在线 · ${(list?.size ?: 0) - online} 离线",
                            color = Color.White, fontSize = 13.sp, fontWeight = FontWeight.Bold,
                        )
                    }
                }
            }

            when {
                list == null -> item { LoadingView() }
                list.isEmpty() -> item {
                    BankEmptyView("还没有节点设备\n在目标机器上安装面板 Agent 并接入后即可在此集中管理")
                }
                else -> items(list, key = { it.id }) { n ->
                    NodeDeviceCard(
                        node = n,
                        online = isNodeOnline(n),
                        onManage = { Router.push(Router.Route.NodeDetail(server, n)) },
                    )
                }
            }

            // 批量执行入口
            if (!list.isNullOrEmpty() && online > 0) {
                item("batch") {
                    androidx.compose.material3.OutlinedButton(
                        onClick = { batchOpen = true },
                        modifier = Modifier.fillMaxWidth().height(44.dp),
                        shape = RoundedCornerShape(22.dp),
                    ) {
                        Icon(Icons.Outlined.PlayCircle, null, Modifier.size(18.dp))
                        Spacer(Modifier.width(6.dp))
                        Text("批量执行脚本（$online 台在线）", fontSize = 13.sp, fontWeight = FontWeight.SemiBold)
                    }
                }
            }
        }
    }

    if (batchOpen) {
        BatchExecDialog(
            server = server,
            targets = list.orEmpty().filter { isNodeOnline(it) },
            onDismiss = { batchOpen = false },
        )
    }
}

/** 设备卡：状态点 + 名称 + 系统/架构 + IP/版本 + 最近上报，右侧「管理」。 */
@Composable
private fun NodeDeviceCard(node: NodeItem, online: Boolean, onManage: () -> Unit) {
    BankCard(Modifier.clickable(onClick = onManage)) {
        Column(Modifier.fillMaxWidth().padding(14.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Box(Modifier.size(9.dp).background(if (online) OkGreen else IdleGray, CircleShape))
                Spacer(Modifier.width(8.dp))
                Text(
                    node.name.ifBlank { node.hostname.ifBlank { "节点 ${node.id}" } },
                    fontSize = 15.sp, fontWeight = FontWeight.Bold,
                    color = MaterialTheme.colorScheme.onSurface,
                    modifier = Modifier.weight(1f),
                )
                Text("管理 ›", fontSize = 12.sp, color = MaterialTheme.colorScheme.primary, fontWeight = FontWeight.SemiBold)
            }
            Spacer(Modifier.height(6.dp))
            Text(
                "${node.os.ifBlank { "未知系统" }} ${node.arch} · ${node.ip.ifBlank { "IP 未知" }}",
                fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            Spacer(Modifier.height(3.dp))
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(seenLabel(node), fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.weight(1f))
                if (node.version.isNotBlank()) {
                    BankTagChip("agent ${node.version}", InfoSky)
                }
            }
        }
    }
}

/** 全员批量执行：同一脚本下发全部在线节点，聚合输出。 */
@Composable
private fun BatchExecDialog(server: ServerInfo, targets: List<NodeItem>, onDismiss: () -> Unit) {
    val scope = rememberCoroutineScope()
    var script by remember { mutableStateOf("") }
    var running by remember { mutableStateOf(false) }
    var confirmRun by remember { mutableStateOf(false) }
    var output by remember { mutableStateOf<String?>(null) }

    AlertDialog(
        onDismissRequest = { if (!running) onDismiss() },
        title = { Text("批量执行 · ${targets.size} 台在线节点") },
        text = {
            Column {
                Text(
                    "同一脚本将依次下发至全部在线节点并聚合输出。",
                    fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                Spacer(Modifier.height(8.dp))
                OutlinedTextField(
                    value = script, onValueChange = { script = it },
                    label = { Text("shell 脚本") },
                    modifier = Modifier.fillMaxWidth(), minLines = 3,
                )
                Spacer(Modifier.height(8.dp))
                output?.let {
                    Text(
                        it.take(4000),
                        fontSize = 11.sp, fontFamily = FontFamily.Monospace,
                        color = MaterialTheme.colorScheme.onSurface,
                        modifier = Modifier.height(200.dp).background(
                            Color(0xFF16213A), RoundedCornerShape(10.dp),
                        ).padding(8.dp),
                    )
                }
            }
        },
        confirmButton = {
            // 点「执行」先二次确认（回显节点数与脚本），确认后才逐节点下发
            TextButton(
                enabled = script.isNotBlank() && !running,
                onClick = { confirmRun = true },
            ) { Text(if (running) "执行中…" else "执行") }
        },
        dismissButton = { TextButton(enabled = !running, onClick = onDismiss) { Text("关闭") } },
    )

    // 批量下发二次确认：回显节点数与脚本摘要，确认钮危险红
    if (confirmRun) {
        AlertDialog(
            onDismissRequest = { if (!running) confirmRun = false },
            title = { Text("确认批量执行") },
            text = { Text("将向 ${targets.size} 台在线节点依次下发以下脚本：\n${script.take(400)}${if (script.length > 400) "…" else ""}\n\n脚本将逐台执行并聚合输出，请确认内容无误。") },
            confirmButton = {
                TextButton(onClick = {
                    confirmRun = false
                    running = true
                    scope.launch {
                        val sb = StringBuilder()
                        // 会话过期（apiGuard 内已退登录）后停止下发剩余节点
                        var sessionLost = false
                        targets.forEach { n ->
                            if (sessionLost) return@forEach
                            sb.appendLine("━━ ${n.name.ifBlank { n.hostname }} ━━")
                            val out = apiGuard(onError = { e ->
                                sb.appendLine(execFailText(e))
                                if (e is UnauthorizedException) sessionLost = true
                            }) { Api.nodeExec(clientFor(server), n.id, script) }
                            if (out != null) sb.appendLine(out.ifBlank { "(无输出)" })
                            output = sb.toString()
                        }
                        if (sessionLost) sb.appendLine("会话已过期，已停止下发剩余节点。")
                        output = sb.toString()
                        running = false
                    }
                }) { Text("全部执行", color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { confirmRun = false }) { Text("取消") } },
        )
    }
}

// ============ 单机管理 ============

private data class QuickCmd(val title: String, val icon: androidx.compose.ui.graphics.vector.ImageVector, val script: String, val danger: Boolean = false)

@Composable
fun NodeDetailScreen(server: ServerInfo, node: NodeItem) {
    val scope = rememberCoroutineScope()
    var busy by remember { mutableStateOf(false) }
    var script by remember { mutableStateOf("") }
    var output by remember { mutableStateOf<String?>(null) }
    var err by remember { mutableStateOf<String?>(null) }
    val history = remember { mutableStateListOf<String>() }
    var rebootConfirm by remember { mutableStateOf(false) }
    var execConfirm by remember { mutableStateOf<String?>(null) }

    val quick = listOf(
        QuickCmd("系统信息", Icons.Outlined.Info, "uname -a && uptime && hostname"),
        QuickCmd("磁盘", Icons.Outlined.Storage, "df -h"),
        QuickCmd("内存", Icons.Outlined.Memory, "free -m"),
        QuickCmd("网络", Icons.Outlined.Language, "ip -4 addr | grep inet"),
        QuickCmd("进程 TOP", Icons.Outlined.PlayCircle, "ps aux --sort=-%cpu | head -15"),
        QuickCmd("重启设备", Icons.Outlined.RestartAlt, "reboot", danger = true),
    )

    fun run(cmd: String) {
        if (busy || cmd.isBlank()) return
        busy = true; err = null
        scope.launch {
            // apiGuard：会话过期自动退登录；连接超时单独文案（脚本可能仍在执行，勿盲目重试）
            apiGuard(onError = { err = execFailText(it) }) {
                val out = Api.nodeExec(clientFor(server), node.id, cmd)
                output = "$ $cmd\n" + out.ifBlank { "(无输出)" }
                if (history.firstOrNull() != cmd) history.add(0, cmd)
                if (history.size > 8) history.removeAt(history.lastIndex)
            }
            busy = false
        }
    }

    Column(Modifier.fillMaxSize().background(MaterialTheme.colorScheme.background)) {
        LazyColumn(
            Modifier.fillMaxSize(),
            verticalArrangement = Arrangement.spacedBy(10.dp),
            contentPadding = androidx.compose.foundation.layout.PaddingValues(start = 14.dp, end = 14.dp, top = 4.dp, bottom = 20.dp),
        ) {
            // 设备信息卡
            item("info") {
                BankCard {
                    Column(Modifier.fillMaxWidth().padding(14.dp)) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Box(Modifier.size(9.dp).background(if (isNodeOnline(node)) OkGreen else IdleGray, CircleShape))
                            Spacer(Modifier.width(8.dp))
                            Text(
                                node.name.ifBlank { node.hostname.ifBlank { "节点 ${node.id}" } },
                                fontSize = 16.sp, fontWeight = FontWeight.Bold, modifier = Modifier.weight(1f),
                            )
                            Text(
                                if (isNodeOnline(node)) "在线" else "离线",
                                fontSize = 12.sp,
                                color = if (isNodeOnline(node)) OkGreen else IdleGray,
                                fontWeight = FontWeight.SemiBold,
                            )
                        }
                        Spacer(Modifier.height(8.dp))
                        KeyValue("系统", "${node.os.ifBlank { "-" }} ${node.arch}")
                        KeyValue("IP", node.ip.ifBlank { "-" }, mono = true)
                        if (node.version.isNotBlank()) KeyValue("Agent", node.version, mono = true)
                        KeyValue("上报", seenLabel(node))
                    }
                }
            }

            // 快捷命令宫格
            item("quick-title") { SectionBarLabel("快捷操作") }
            item("quick") {
                BankCard {
                    Column(Modifier.fillMaxWidth().padding(vertical = 4.dp)) {
                        quick.chunked(3).forEach { rowItems ->
                            Row(Modifier.fillMaxWidth()) {
                                rowItems.forEach { q ->
                                    Box(Modifier.weight(1f), contentAlignment = Alignment.Center) {
                                        BankTile(
                                            icon = q.icon,
                                            title = q.title,
                                            tint = if (q.danger) DangerRed else InfoSky,
                                            modifier = Modifier.fillMaxWidth(),
                                            onClick = {
                                                if (q.danger) rebootConfirm = true else run(q.script)
                                            },
                                        )
                                    }
                                }
                                repeat(3 - rowItems.size) { Box(Modifier.weight(1f)) }
                            }
                        }
                    }
                }
            }

            // 自由执行
            item("exec-title") { SectionBarLabel("远程执行") }
            item("exec") {
                BankCard {
                    Column(Modifier.fillMaxWidth().padding(14.dp)) {
                        OutlinedTextField(
                            value = script, onValueChange = { script = it },
                            label = { Text("shell 脚本") },
                            modifier = Modifier.fillMaxWidth(), minLines = 3,
                        )
                        if (history.isNotEmpty()) {
                            Spacer(Modifier.height(8.dp))
                            Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                history.take(3).forEach { h ->
                                    BankTagChip(h.take(18), InfoSky, modifier = Modifier.clickable { script = h })
                                }
                            }
                        }
                        Spacer(Modifier.height(10.dp))
                        androidx.compose.material3.Button(
                            onClick = { execConfirm = script },
                            enabled = script.isNotBlank() && !busy,
                            modifier = Modifier.fillMaxWidth().height(42.dp),
                            shape = RoundedCornerShape(21.dp),
                            colors = BankPrimaryButtonColors(),
                        ) {
                            Icon(Icons.Outlined.Terminal, null, Modifier.size(17.dp))
                            Spacer(Modifier.width(6.dp))
                            Text(if (busy) "执行中…" else "执行", fontSize = 14.sp, fontWeight = FontWeight.SemiBold)
                        }
                        err?.let {
                            Spacer(Modifier.height(8.dp))
                            Text(it, fontSize = 12.sp, color = MaterialTheme.colorScheme.error)
                        }
                    }
                }
            }

            // 输出
            output?.let { o ->
                item("out-title") { SectionBarLabel("执行输出") }
                item("out") { CodeBlock(o, modifier = Modifier.fillMaxWidth(), height = 260.dp) }
            }
        }
    }

    if (rebootConfirm) {
        AlertDialog(
            onDismissRequest = { rebootConfirm = false },
            title = { Text("重启设备") },
            text = { Text("将向节点「${node.name.ifBlank { node.hostname }}」下发 reboot 命令，设备会立即重启。确认执行？") },
            confirmButton = {
                TextButton(onClick = {
                    rebootConfirm = false
                    run("reboot")
                }) { Text("重启", color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { rebootConfirm = false }) { Text("取消") } },
        )
    }

    // 自由 shell 执行确认：回显节点名与脚本摘要，确认钮危险红
    execConfirm?.let { cmd ->
        AlertDialog(
            onDismissRequest = { execConfirm = null },
            title = { Text("执行脚本") },
            text = { Text("将向节点「${node.name.ifBlank { node.hostname }}」执行以下脚本：\n${cmd.take(400)}${if (cmd.length > 400) "…" else ""}\n\n请确认脚本内容，误操作可能影响节点服务。") },
            confirmButton = {
                TextButton(onClick = { execConfirm = null; run(cmd) }) { Text("执行", color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { execConfirm = null }) { Text("取消") } },
        )
    }
}
