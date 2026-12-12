// ProcNodesScreen.kt —— 进程管理（列表/kill + systemd 服务控制）。
// 节点管理已升级为「多机管理」，见 NodeScreens.kt（MultiDeviceScreen / NodeDetailScreen）。
package cn.clupanel.panel.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.FilterChip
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
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import cn.clupanel.panel.data.Api
import cn.clupanel.panel.data.NodeItem
import cn.clupanel.panel.data.ProcInfo
import cn.clupanel.panel.data.ServerInfo
import cn.clupanel.panel.data.ServiceInfo
import cn.clupanel.panel.data.clientFor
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

    fun act(block: suspend () -> Unit) {
        if (busy) return
        busy = true
        scope.launch {
            // apiGuard：会话过期自动退登录；其余错误写 err 横幅，成功才刷新并清横幅
            apiGuard(onError = { err = it.message ?: "操作失败" }) { block() }?.let { reload++; err = null }
            busy = false
        }
    }

    LaunchedEffect(server.host, reload, tab, sort) {
        if (tab == "进程") {
            apiGuard(onError = { err = it.message }) { Api.procList(clientFor(server), sort) }?.let { procs = it }
        } else {
            apiGuard(onError = { err = it.message }) { Api.procServices(clientFor(server)) }?.let { services = it }
        }
    }

    Column(Modifier.fillMaxSize().background(MaterialTheme.colorScheme.background)) {
        PageHeader("进程管理", "进程与服务控制") {
            IconButton(onClick = { reload++ }) { Icon(Icons.Outlined.Refresh, "刷新", tint = MaterialTheme.colorScheme.onSurfaceVariant) }
        }
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            listOf("进程", "服务").forEach { FilterChip(selected = tab == it, onClick = { tab = it }, label = { Text(it) }) }
            if (tab == "进程") {
                listOf("cpu" to "按CPU", "mem" to "按内存").forEach { (k, l) ->
                    FilterChip(selected = sort == k, onClick = { sort = k }, label = { Text(l) })
                }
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
                        BankCard {
                            Row(Modifier.padding(horizontal = 14.dp, vertical = 10.dp), verticalAlignment = Alignment.CenterVertically) {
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
                    items(list) { s ->
                        BankCard {
                            Column(Modifier.padding(horizontal = 14.dp, vertical = 10.dp)) {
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
        // 标题点明动作；stop/restart 属危险操作，确认钮警示红（start 保持主色）
        val label = when (action) { "stop" -> "停止"; "restart" -> "重启"; else -> "启动" }
        val confirmColor = if (action == "stop" || action == "restart") MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.primary
        AlertDialog(
            onDismissRequest = { svcTarget = null },
            title = { Text("${label}服务") },
            text = { Text("对 ${s.unit} 执行 $label？执行中服务会短暂中断。") },
            confirmButton = {
                TextButton(onClick = { act { Api.procServiceAction(clientFor(server), s.unit, action); svcTarget = null } }) { Text(label, color = confirmColor) }
            },
            dismissButton = { TextButton(onClick = { svcTarget = null }) { Text("取消") } },
        )
    }
}

