// CronScreen.kt —— 计划任务：列表 + 启停 + 立即执行 + 删除 + 执行日志 + 新建 shell 任务。
package cn.hanyuxin.panel.ui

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
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.outlined.Schedule
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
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
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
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
    val ctx = LocalContext.current
    var logs by remember { mutableStateOf<Pair<Task, PageResp<TaskLog>>?>(null) }
    var logPage by remember { mutableStateOf(1) }
    var logDetail by remember { mutableStateOf<TaskLog?>(null) }
    var createOpen by remember { mutableStateOf(false) }
    var nName by remember { mutableStateOf("") }
    var nSpec by remember { mutableStateOf("0 3 * * *") }
    var nCmd by remember { mutableStateOf("") }
    var runTarget by remember { mutableStateOf<Task?>(null) }
    var confirmDel by remember { mutableStateOf<Task?>(null) }

    /** refresh=false 用于看日志/详情等只读路径：不触发全量列表刷新。 */
    fun act(refresh: Boolean = true, block: suspend () -> Unit) {
        if (busy) return
        busy = true
        scope.launch {
            // apiGuard：会话过期自动退登录；其余错误写 err 横幅，成功才（按需）刷新并清横幅
            apiGuard(onError = { err = it.message ?: "操作失败" }) { block() }?.let {
                if (refresh) reload++
                err = null
            }
            busy = false
        }
    }

    /** 关闭新建对话框并清理输入（onDismiss 与取消共用）。 */
    fun closeCreate() { createOpen = false; nName = ""; nSpec = ""; nCmd = "" }

    LaunchedEffect(server.host, reload) {
        apiGuard(onError = { err = it.message }) { Api.tasks(clientFor(server)) }?.let { tasks = it }
    }

    Column(Modifier.fillMaxSize().background(MaterialTheme.colorScheme.background)) {
        PageHeader("计划任务", "定时脚本与备份") {
            IconButton(onClick = { reload++ }) { Icon(Icons.Outlined.Refresh, "刷新", tint = MaterialTheme.colorScheme.onSurfaceVariant) }
        }
        Column(Modifier.padding(horizontal = 14.dp)) {
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.padding(bottom = 8.dp)) {
                ActionChip("新建脚本任务", busy) { createOpen = true }
            }
        }
        ErrorBanner(err)
        val list = tasks
        when {
            list == null -> LoadingView()
            list.isEmpty() -> EmptyView("没有计划任务")
            else -> LazyColumn(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                items(list, key = { it.id }) { t ->
                    Column(Modifier.padding(horizontal = 14.dp)) {
                        PanelCard {
                            Row(verticalAlignment = Alignment.CenterVertically) {
                                IconBadge(
                                    Icons.Outlined.Schedule, BrandBlue,
                                )
                                Spacer(Modifier.width(12.dp))
                                Column(Modifier.weight(1f).clickable {
                                    // 只读路径：refresh=false，看日志不全刷任务列表
                                    act(refresh = false) { Api.taskLogs(clientFor(server), t.id).let { logs = t to it; logPage = 1 } }
                                }) {
                                    Text(t.name, fontWeight = FontWeight.SemiBold, fontSize = 15.sp)
                                    Text(
                                        "${TASK_TYPES[t.type] ?: t.type} · ${t.spec}",
                                        fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant, fontFamily = FontFamily.Monospace,
                                    )
                                }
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
                                ActionChip("日志", busy) {
                                    act(refresh = false) { Api.taskLogs(clientFor(server), t.id).let { logs = t to it; logPage = 1 } }
                                }
                                ActionChip("执行", busy) { runTarget = t }
                                ActionChip("删除", busy, danger = true) { confirmDel = t }
                            }
                        }
                    }
                }
            }
        }
    }

    // 执行日志
    logs?.let { (t, page) ->
        AlertDialog(
            onDismissRequest = { logs = null },
            title = { Text("执行日志 · ${t.name}") },
            text = {
                Column(Modifier.height(340.dp)) {
                    if (page.items.isEmpty()) Text("暂无执行记录", color = MaterialTheme.colorScheme.onSurfaceVariant)
                    LazyColumn(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        items(page.items, key = { it.id }) { l ->
                            Column(Modifier.fillMaxWidth().clickable {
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
                    // 分页：已加载 X/共 Y 条；还有余量时提供「加载更多」追加下一页
                    Text("已加载 ${page.items.size}/${page.total} 条", fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    if (page.items.size < page.total) {
                        TextButton(enabled = !busy, onClick = {
                            act(refresh = false) {
                                val next = Api.taskLogs(clientFor(server), t.id, logPage + 1)
                                logs = t to PageResp(next.total, page.items + next.items)
                                logPage++
                            }
                        }) { Text(if (busy) "加载中…" else "加载更多") }
                    }
                }
            },
            confirmButton = { TextButton(onClick = { logs = null }) { Text("关闭") } },
        )
    }
    // 立即执行确认
    runTarget?.let { rt ->
        AlertDialog(
            onDismissRequest = { runTarget = null },
            title = { Text("立即执行") },
            text = { Text("立即执行任务「${rt.name}」？任务将在服务器上运行一次，结果可在执行日志中查看。") },
            confirmButton = {
                TextButton(onClick = {
                    runTarget = null
                    act {
                        Api.taskRun(clientFor(server), rt.id)
                        android.widget.Toast.makeText(ctx, "已触发执行", android.widget.Toast.LENGTH_SHORT).show()
                    }
                }) { Text("执行") }
            },
            dismissButton = { TextButton(onClick = { runTarget = null }) { Text("取消") } },
        )
    }
    // 日志详情
    logDetail?.let { l ->
        AlertDialog(
            onDismissRequest = { logDetail = null },
            title = { Text("输出 · ${l.status}") },
            text = { Text(l.output.ifBlank { "(无输出)" }.take(5000), fontSize = 11.sp, fontFamily = FontFamily.Monospace, modifier = Modifier.height(320.dp)) },
            confirmButton = { TextButton(onClick = { logDetail = null }) { Text("关闭") } },
        )
    }
    // 新建
    if (createOpen) {
        AlertDialog(
            onDismissRequest = { closeCreate() },
            title = { Text("新建脚本任务") },
            text = {
                Column {
                    OutlinedTextField(value = nName, onValueChange = { nName = it }, label = { Text("任务名") }, modifier = Modifier.fillMaxWidth())
                    Spacer(Modifier.height(6.dp))
                    OutlinedTextField(value = nSpec, onValueChange = { nSpec = it }, label = { Text("cron 表达式（分 时 日 月 周）") }, modifier = Modifier.fillMaxWidth())
                    Spacer(Modifier.height(6.dp))
                    OutlinedTextField(value = nCmd, onValueChange = { nCmd = it }, label = { Text("shell 命令") }, modifier = Modifier.fillMaxWidth(), minLines = 3)
                }
            },
            confirmButton = {
                TextButton(enabled = nName.isNotBlank() && nSpec.isNotBlank() && nCmd.isNotBlank() && !busy, onClick = {
                    act { Api.taskCreate(clientFor(server), nName.trim(), nSpec.trim(), nCmd.trim()); closeCreate() }
                }) { Text("创建") }
            },
            dismissButton = { TextButton(onClick = { closeCreate() }) { Text("取消") } },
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
