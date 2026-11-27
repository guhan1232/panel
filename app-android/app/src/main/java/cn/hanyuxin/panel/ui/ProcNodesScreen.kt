// ProcNodesScreen.kt —— 进程管理（列表/kill + systemd 服务控制）与节点管理（状态/远程执行）。
package cn.hanyuxin.panel.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Refresh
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
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import cn.hanyuxin.panel.data.Api
import cn.hanyuxin.panel.data.NodeItem
import cn.hanyuxin.panel.data.ProcInfo
import cn.hanyuxin.panel.data.ServerInfo
import cn.hanyuxin.panel.data.ServiceInfo
import cn.hanyuxin.panel.data.clientFor
import kotlinx.coroutines.launch

// ============ 进程管理 ============

@Composable
fun ProcScreen(server: ServerInfo) {
    val scope = rememberCoroutineScope()
    var sort by remember { mutableStateOf("cpu") }
    var procs by remember { mutableStateOf<List<ProcInfo>?>(null) }
    var services by remember { mutableStateOf<List<ServiceInfo>?>(null) }
    var reload by remember { mutableStateOf(0) }
    var err by remember { mutableStateOf<String?>(null) }
    var busy by remember { mutableStateOf(false) }
    var tab by remember { mutableStateOf("进程") }
    var killTarget by remember { mutableStateOf<ProcInfo?>(null) }
    var svcTarget by remember { mutableStateOf<Pair<ServiceInfo, String>?>(null) }

    // 统一变更守卫：busy 互斥保留；401 由 apiGuard 回登录；成功 reload++ 且 err=null
    fun act(onError: (Exception) -> Unit = { err = it.message ?: "操作失败" }, block: suspend () -> Unit) {
        if (busy) return
        busy = true
        scope.launch {
            try {
                val ok = apiGuard(onError = onError) { block() }
                if (ok != null) { reload++; err = null }
            } finally { busy = false }
        }
    }

    LaunchedEffect(server.host, reload, tab, sort) {
        if (tab == "进程") {
            apiGuard(onError = { err = it.message }) { Api.procList(clientFor(server), sort) }?.let { procs = it }
        } else {
            apiGuard(onError = { err = it.message }) { Api.procServices(clientFor(server)) }?.let { services = it }
        }
    }

    PageScaffold(
        title = "进程管理", onBack = { Router.pop() },
        modifier = Modifier.padding(start = 16.dp, end = 16.dp, bottom = 16.dp),
        actions = { IconButton(onClick = { reload++ }) { Icon(Icons.Outlined.Refresh, "刷新") } },
    ) {
        // Tab 与排序分两行（Segmented 替代 FilterChip）
        Column(verticalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.padding(bottom = 8.dp)) {
            Segmented(listOf("进程", "服务"), if (tab == "进程") 0 else 1, onSelect = { i -> tab = if (i == 0) "进程" else "服务" })
            if (tab == "进程") {
                Segmented(listOf("按CPU", "按内存"), if (sort == "cpu") 0 else 1, onSelect = { i -> sort = if (i == 0) "cpu" else "mem" })
            }
        }
        Spacer(Modifier.height(8.dp))
        ErrorBanner(err)
        if (tab == "进程") {
            val list = procs
            when {
                list == null -> LoadingView()
                list.isEmpty() -> EmptyView("无进程数据")
                else -> LazyColumn(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    items(list, key = { it.pid }) { p ->
                        ListRowCard {
                            Row(verticalAlignment = Alignment.CenterVertically) {
                                Column(Modifier.weight(1f)) {
                                    Text("${p.name} (${p.pid})", fontWeight = FontWeight.SemiBold, fontFamily = FontFamily.Monospace, fontSize = 13.sp)
                                    Text("CPU ${pct(p.cpu)} · 内存 ${pct(p.mem_pct.toDouble())}", fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                }
                                ActionChip("结束", busy, danger = true) { killTarget = p }
                            }
                        }
                    }
                }
            }
        } else {
            val list = services
            when {
                list == null -> LoadingView()
                list.isEmpty() -> EmptyView("无服务数据")
                else -> LazyColumn(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    items(list, key = { it.unit }) { s ->
                        ListRowCard {
                            Column {
                                Row(verticalAlignment = Alignment.CenterVertically) {
                                    Column(Modifier.weight(1f)) {
                                        Text(s.unit, fontWeight = FontWeight.SemiBold, fontFamily = FontFamily.Monospace, fontSize = 13.sp)
                                        Text("${s.active}/${s.sub} · ${s.enabled}", fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                    }
                                    val running = s.active == "active"
                                    ActionChip(if (running) "停止" else "启动", busy) {
                                        svcTarget = s to if (running) "stop" else "start"
                                    }
                                    ActionChip("重启", busy) { svcTarget = s to "restart" }
                                }
                                if (s.description.isNotBlank()) {
                                    Text(s.description, fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                }
                            }
                        }
                    }
                }
            }
        }
    }

    killTarget?.let { p ->
        AlertDialog(
            onDismissRequest = { killTarget = null },
            title = { Text("结束进程") },
            text = { Text("结束 ${p.name} (PID ${p.pid})？服务类进程可能被 systemd 自动拉起。") },
            confirmButton = { TextButton(onClick = { act { Api.procKill(clientFor(server), p.pid, false); killTarget = null } }) { Text("结束", color = MaterialTheme.colorScheme.error) } },
            dismissButton = { TextButton(onClick = { killTarget = null }) { Text("取消") } },
        )
    }
    svcTarget?.let { (s, action) ->
        val cn = if (action == "stop") "停止" else if (action == "start") "启动" else "重启"
        AlertDialog(
            onDismissRequest = { svcTarget = null },
            title = { Text("${cn}服务") },
            text = { Text("确认对服务 ${s.unit} 执行「${cn}」操作？") },
            confirmButton = {
                TextButton(onClick = { act { Api.procServiceAction(clientFor(server), s.unit, action); svcTarget = null } }) {
                    // stop/restart 影响运行中的服务，确认按钮用危险色
                    Text(cn, color = if (action == "start") MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.error)
                }
            },
            dismissButton = { TextButton(onClick = { svcTarget = null }) { Text("取消") } },
        )
    }
}

// ============ 节点管理 ============

/** 节点 last_seen 时效：尽力解析 ISO-8601（Instant / LocalDateTime）；解析失败返回 null 不判定。true=超过 10 分钟疑似离线。 */
private fun lastSeenStale(lastSeen: String): Boolean? {
    if (lastSeen.isBlank()) return null
    val mins = try {
        java.time.Duration.between(java.time.Instant.parse(lastSeen), java.time.Instant.now()).toMinutes()
    } catch (_: Exception) {
        try {
            java.time.Duration.between(java.time.LocalDateTime.parse(lastSeen.take(19)), java.time.LocalDateTime.now()).toMinutes()
        } catch (_: Exception) {
            return null
        }
    }
    return mins > 10
}

@Composable
fun NodesScreen(server: ServerInfo) {
    val scope = rememberCoroutineScope()
    var nodes by remember { mutableStateOf<List<NodeItem>?>(null) }
    var reload by remember { mutableStateOf(0) }
    var err by remember { mutableStateOf<String?>(null) }
    var busy by remember { mutableStateOf(false) }
    var execTarget by remember { mutableStateOf<NodeItem?>(null) }
    var execCmd by remember { mutableStateOf("") }
    var execOut by remember { mutableStateOf<String?>(null) }
    var execConfirm by remember { mutableStateOf(false) }

    // 统一变更守卫：busy 互斥保留；401 由 apiGuard 回登录；成功 reload++ 且 err=null；执行失败落到执行输出区
    fun act(onError: (Exception) -> Unit = { err = it.message ?: "操作失败" }, block: suspend () -> Unit) {
        if (busy) return
        busy = true
        scope.launch {
            try {
                val ok = apiGuard(onError = onError) { block() }
                if (ok != null) { reload++; err = null }
            } finally { busy = false }
        }
    }

    LaunchedEffect(server.host, reload) {
        apiGuard(onError = { err = it.message }) { Api.nodes(clientFor(server)) }?.let { nodes = it }
    }

    PageScaffold(
        title = "节点管理", onBack = { Router.pop() },
        modifier = Modifier.padding(start = 16.dp, end = 16.dp, bottom = 16.dp),
        actions = { IconButton(onClick = { reload++ }) { Icon(Icons.Outlined.Refresh, "刷新") } },
    ) {
        Spacer(Modifier.height(8.dp))
        ErrorBanner(err)
        val list = nodes
        when {
            list == null -> LoadingView()
            list.isEmpty() -> EmptyView("没有节点；新增节点请用 Web 端")
            else -> LazyColumn(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                items(list, key = { it.id }) { n ->
                    ListRowCard {
                        Column {
                            Row(verticalAlignment = Alignment.CenterVertically) {
                                Text(n.name.ifBlank { n.hostname }, fontWeight = FontWeight.SemiBold, modifier = Modifier.weight(1f))
                                // last_seen 时效着色：尽力解析 ISO-8601，超 10 分钟判疑似离线（解析失败不判）
                                val (seenText, seenColor) = when {
                                    n.last_seen.isBlank() -> "未上报" to IdleGray
                                    lastSeenStale(n.last_seen) == true -> "疑似离线" to IdleGray
                                    else -> "已上报" to OkGreen
                                }
                                TagChip(seenText, seenColor)
                            }
                            Text("${n.os} ${n.arch} · ${n.ip}", fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                            if (n.last_seen.isNotBlank()) {
                                Text("最近上报 ${n.last_seen.take(19)}", fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                            }
                            Spacer(Modifier.height(8.dp))
                            Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                ActionChip("执行脚本", busy) { execTarget = n; execOut = null; execCmd = ""; execConfirm = false }
                            }
                        }
                    }
                }
            }
        }
    }

    execTarget?.let { n ->
        AlertDialog(
            onDismissRequest = { execTarget = null },
            title = { Text("节点执行 · ${n.name.ifBlank { n.hostname }}") },
            text = {
                Column {
                    OutlinedTextField(value = execCmd, onValueChange = { execCmd = it }, label = { Text("shell 脚本") }, modifier = Modifier.fillMaxWidth(), minLines = 3)
                    Spacer(Modifier.height(8.dp))
                    execOut?.let { CodeBlock(it.take(4000), height = 220.dp) }
                }
            },
            confirmButton = {
                TextButton(enabled = execCmd.isNotBlank() && !busy, onClick = { execConfirm = true }) { Text("执行") }
            },
            dismissButton = { TextButton(onClick = { execTarget = null }) { Text("关闭") } },
        )
        // 执行前二次确认：回显目标节点名，确认按钮红色
        if (execConfirm) {
            AlertDialog(
                onDismissRequest = { execConfirm = false },
                title = { Text("确认执行") },
                text = { Text("即将在节点「${n.name.ifBlank { n.hostname }}」上执行以下脚本：\n\n${execCmd.take(500)}") },
                confirmButton = {
                    TextButton(onClick = {
                        execConfirm = false
                        // SocketTimeoutException：无法区分脚本是否已在节点上执行，提示勿盲目重试
                        act(onError = { e ->
                            execOut = if (e is java.net.SocketTimeoutException)
                                "连接超时：脚本可能仍在节点上执行，请稍后在节点上核对结果，勿盲目重试破坏性脚本"
                            else
                                "执行失败: ${e.message}"
                        }) {
                            execOut = Api.nodeExec(clientFor(server), n.id, execCmd)
                            execCmd = ""
                        }
                    }) { Text("执行", color = MaterialTheme.colorScheme.error) }
                },
                dismissButton = { TextButton(onClick = { execConfirm = false }) { Text("取消") } },
            )
        }
    }
}
