// CronScreen.kt —— 计划任务：列表 + 启停 + 立即执行 + 删除 + 执行日志 + 新建 shell 任务。
package cn.hanyuxin.panel.ui

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Switch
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
import cn.hanyuxin.panel.data.PageResp
import cn.hanyuxin.panel.data.ServerInfo
import cn.hanyuxin.panel.data.Task
import cn.hanyuxin.panel.data.TaskLog
import cn.hanyuxin.panel.data.clientFor
import kotlinx.coroutines.launch

private val TASK_TYPES = mapOf(
    "shell" to "脚本", "backup_dir" to "目录备份", "visit_url" to "访问URL",
    "backup_db" to "数据库备份", "log_rotate" to "日志轮转", "sys_update" to "系统更新",
)

@Composable
fun CronScreen(server: ServerInfo) {
    val scope = rememberCoroutineScope()
    var tasks by remember { mutableStateOf<List<Task>?>(null) }
    var reload by remember { mutableStateOf(0) }
    var err by remember { mutableStateOf<String?>(null) }
    var busy by remember { mutableStateOf(false) }
    var logs by remember { mutableStateOf<Pair<Task, PageResp<TaskLog>>?>(null) }
    var logPage by remember { mutableStateOf(1) }
    var logDetail by remember { mutableStateOf<TaskLog?>(null) }
    var createOpen by remember { mutableStateOf(false) }
    var createErr by remember { mutableStateOf<String?>(null) }
    var nName by remember { mutableStateOf("") }
    var nSpec by remember { mutableStateOf("0 3 * * *") }
    var nCmd by remember { mutableStateOf("") }
    var confirmDel by remember { mutableStateOf<Task?>(null) }
    var confirmRun by remember { mutableStateOf<Task?>(null) }
    var notice by remember { mutableStateOf<Notice?>(null) }

    // 统一变更守卫：busy 互斥保留；401 由 apiGuard 回登录；成功清 err；refresh=false 用于查看类操作（看日志/日志详情）不全刷列表
    fun act(refresh: Boolean = true, onError: (Exception) -> Unit = { err = it.message ?: "操作失败" }, block: suspend () -> Unit) {
        if (busy) return
        busy = true
        scope.launch {
            try {
                val ok = apiGuard(onError = onError) { block() }
                if (ok != null) { if (refresh) reload++; err = null }
            } finally { busy = false }
        }
    }

    LaunchedEffect(server.host, reload) {
        apiGuard(onError = { err = it.message }) { Api.tasks(clientFor(server)) }?.let { tasks = it }
    }

    PageScaffold(
        title = "计划任务", onBack = { Router.pop() },
        modifier = Modifier.padding(start = 16.dp, end = 16.dp, bottom = 16.dp),
        actions = { IconButton(onClick = { reload++ }) { Icon(Icons.Outlined.Refresh, "刷新") } },
    ) {
        NoticeBar(notice, onDismiss = { notice = null })
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.padding(bottom = 8.dp)) {
            ActionChip("新建脚本任务", busy) { createOpen = true; createErr = null }
        }
        ErrorBanner(err)
        val list = tasks
        when {
            list == null -> LoadingView()
            list.isEmpty() -> EmptyView("没有计划任务")
            else -> LazyColumn(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                items(list, key = { it.id }) { t ->
                    ListRowCard {
                        Column {
                            Row(verticalAlignment = Alignment.CenterVertically) {
                                Column(Modifier.weight(1f).clickable {
                                    // 查看日志：不全刷列表（refresh=false）
                                    act(refresh = false) { Api.taskLogs(clientFor(server), t.id).let { logs = t to it; logPage = 1 } }
                                }) {
                                    Text(t.name, fontWeight = FontWeight.SemiBold)
                                    Text(
                                        "${TASK_TYPES[t.type] ?: t.type} · ${t.spec}",
                                        fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant, fontFamily = FontFamily.Monospace,
                                    )
                                }
                                TagChip(if (t.enabled) "启用" else "停用", if (t.enabled) OkGreen else IdleGray)
                                Spacer(Modifier.width(6.dp))
                                Switch(checked = t.enabled, onCheckedChange = { act { Api.taskToggle(clientFor(server), t.id) } })
                            }
                            if (t.last_status.isNotBlank() && t.last_status != "-") {
                                val c = when (t.last_status) {
                                    "success" -> OkGreen; "failed", "timeout" -> MaterialTheme.colorScheme.error
                                    "running" -> WarnAmber; else -> IdleGray
                                }
                                Text("上次：${t.last_status} ${t.last_run_at?.take(19) ?: ""}", fontSize = 11.sp, color = c, modifier = Modifier.padding(top = 4.dp))
                            }
                            Spacer(Modifier.height(8.dp))
                            Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                ActionChip("执行", busy) { confirmRun = t }
                                ActionChip("删除", busy, danger = true) { confirmDel = t }
                            }
                        }
                    }
                }
            }
        }
    }

    // 执行日志（弹窗内维护分页：加载更多追加 items，不整弹重开）
    logs?.let { (t, page) ->
        AlertDialog(
            onDismissRequest = { logs = null },
            title = { Text("执行日志 · ${t.name}") },
            text = {
                Column(Modifier.height(340.dp)) {
                    if (page.items.isEmpty()) Text("暂无执行记录", color = MaterialTheme.colorScheme.onSurfaceVariant)
                    LazyColumn(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        items(page.items, key = { it.id }) { l ->
                            Column(Modifier.fillMaxWidth().clickable {
                                // 查看日志详情：不全刷列表（refresh=false）
                                act(refresh = false) { Api.taskLogDetail(clientFor(server), l.id)?.let { logDetail = it } }
                            }) {
                                Row {
                                    val c = when (l.status) {
                                        "success" -> OkGreen; "failed", "timeout" -> MaterialTheme.colorScheme.error
                                        "running" -> WarnAmber; else -> IdleGray
                                    }
                                    Text(l.status, fontSize = 12.sp, color = c, fontWeight = FontWeight.Medium)
                                    Spacer(Modifier.width(8.dp))
                                    Text("${l.trigger} · ${l.start_at.take(19)} · ${l.cost_ms}ms", fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                }
                            }
                        }
                    }
                    Spacer(Modifier.height(6.dp))
                    Text("已加载 ${page.items.size}/共 ${page.total} 条", fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    if (page.items.size < page.total) {
                        TextButton(enabled = !busy, onClick = {
                            act(refresh = false) {
                                val cur = logs ?: return@act
                                // 按 id 去重后追加，避免数据变动时 LazyColumn 重复 key
                                val known = cur.second.items.map { it.id }.toSet()
                                val more = Api.taskLogs(clientFor(server), cur.first.id, logPage + 1)
                                logs = cur.first to PageResp(cur.second.total, cur.second.items + more.items.filter { it.id !in known })
                                logPage++
                            }
                        }) { Text(if (busy) "加载中…" else "加载更多") }
                    }
                }
            },
            confirmButton = { TextButton(onClick = { logs = null }) { Text("关闭") } },
        )
    }
    // 日志详情
    logDetail?.let { l ->
        AlertDialog(
            onDismissRequest = { logDetail = null },
            title = { Text("输出 · ${l.status}") },
            text = { CodeBlock(l.output.ifBlank { "(无输出)" }.take(5000), height = 320.dp) },
            confirmButton = { TextButton(onClick = { logDetail = null }) { Text("关闭") } },
        )
    }
    // 新建（onDismissRequest 与「取消」共用同一关闭 lambda，统一清空全部输入含 nSpec）
    val closeCreate = {
        createOpen = false; nName = ""; nSpec = ""; nCmd = ""; createErr = null
    }
    if (createOpen) {
        AlertDialog(
            onDismissRequest = closeCreate,
            title = { Text("新建脚本任务") },
            text = {
                Column {
                    OutlinedTextField(value = nName, onValueChange = { nName = it }, label = { Text("任务名") }, modifier = Modifier.fillMaxWidth())
                    Spacer(Modifier.height(6.dp))
                    OutlinedTextField(value = nSpec, onValueChange = { nSpec = it }, label = { Text("cron 表达式（分 时 日 月 周）") }, modifier = Modifier.fillMaxWidth())
                    Spacer(Modifier.height(6.dp))
                    OutlinedTextField(value = nCmd, onValueChange = { nCmd = it }, label = { Text("shell 命令") }, modifier = Modifier.fillMaxWidth(), minLines = 3)
                    ErrorBanner(createErr)
                }
            },
            confirmButton = {
                TextButton(enabled = !busy, onClick = {
                    // 提交前本地校验：spec/command 非空，错误就地显示在弹窗内
                    when {
                        nName.isBlank() -> createErr = "任务名不能为空"
                        nSpec.isBlank() -> createErr = "cron 表达式不能为空"
                        nCmd.isBlank() -> createErr = "shell 命令不能为空"
                        else -> act(onError = { e -> createErr = e.message ?: "创建失败" }) {
                            Api.taskCreate(clientFor(server), nName.trim(), nSpec.trim(), nCmd.trim())
                            closeCreate()
                        }
                    }
                }) { Text("创建") }
            },
            dismissButton = { TextButton(onClick = { closeCreate() }) { Text("取消") } },
        )
    }
    // 立即执行确认
    confirmRun?.let { t ->
        AlertDialog(
            onDismissRequest = { confirmRun = null },
            title = { Text("立即执行") },
            text = { Text("立即执行任务「${t.name}」？其命令将马上在服务器上运行一次。") },
            confirmButton = {
                TextButton(onClick = { confirmRun = null; act { Api.taskRun(clientFor(server), t.id); notice = Notice("已触发执行") } }) { Text("执行") }
            },
            dismissButton = { TextButton(onClick = { confirmRun = null }) { Text("取消") } },
        )
    }
    // 删除确认
    confirmDel?.let { t ->
        AlertDialog(
            onDismissRequest = { confirmDel = null },
            title = { Text("删除任务") },
            text = { Text("将删除任务「${t.name}」及其执行日志。") },
            confirmButton = {
                TextButton(onClick = { act { Api.taskDelete(clientFor(server), t.id); confirmDel = null } }) { Text("删除", color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { confirmDel = null }) { Text("取消") } },
        )
    }
}
