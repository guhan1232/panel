// DockerScreen.kt —— Docker 管理：状态概览 + 容器（启停/重启/删除/日志）+ 镜像（列表/拉取/清理）。
package cn.hanyuxin.panel.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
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
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.CleaningServices
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.Download
import androidx.compose.material.icons.outlined.PlayCircle
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.RestartAlt
import androidx.compose.material.icons.outlined.StopCircle
import androidx.compose.material.icons.outlined.ViewInAr
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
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
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import cn.hanyuxin.panel.data.Api
import cn.hanyuxin.panel.data.DockerOverview
import cn.hanyuxin.panel.data.ServerInfo
import cn.hanyuxin.panel.data.clientFor
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonPrimitive

/** docker 原生 JSON 字段取字符串（大写开头字段：ID/Names/Image/State/Status/Ports 等）。 */
internal fun jstr(m: Map<String, JsonElement>, key: String): String =
    (m[key] as? JsonPrimitive)?.content ?: ""

@Composable
fun DockerScreen(server: ServerInfo) {
    val scope = rememberCoroutineScope()
    var overview by remember { mutableStateOf<DockerOverview?>(null) }
    var tab by remember { mutableStateOf("容器") }
    var reload by remember { mutableStateOf(0) }
    var err by remember { mutableStateOf<String?>(null) }
    var containers by remember { mutableStateOf<List<Map<String, JsonElement>>?>(null) }
    var images by remember { mutableStateOf<List<Map<String, JsonElement>>?>(null) }
    var busy by remember { mutableStateOf(false) }
    var query by remember { mutableStateOf("") }
    var logs by remember { mutableStateOf<Pair<String, String>?>(null) }
    var pullOpen by remember { mutableStateOf(false) }
    var pullImage by remember { mutableStateOf("") }
    var pullOut by remember { mutableStateOf<String?>(null) }
    // 清理悬空镜像的二次确认
    var pruneConfirm by remember { mutableStateOf(false) }

    fun act(block: suspend () -> Unit) {
        if (busy) return
        busy = true
        scope.launch {
            // apiGuard：401 回登录，其余错误进 err；成功才清 err 并刷新列表
            val ok = apiGuard(onError = { err = it.message ?: "操作失败" }) { block() }
            if (ok != null) { err = null; reload++ }
            busy = false
        }
    }

    fun viewLogs(name: String) {
        scope.launch {
            apiGuard(onError = { err = it.message }) { Api.dockerLogs(clientFor(server), name, tail = 500) }?.let { logs = name to it }
        }
    }

    // 概览只随 host/刷新拉取：切 tab 不再重拉 overview
    LaunchedEffect(server.host, reload) {
        apiGuard(onError = { err = it.message }) { Api.dockerOverview(clientFor(server)) }?.let { overview = it; err = null }
    }
    // 列表随 host/刷新/tab 拉取；切 tab 先清旧列表，避免重拉期间展示串页数据
    LaunchedEffect(server.host, reload, tab) {
        if (tab == "容器") {
            containers = null
            apiGuard(onError = { err = it.message }) { Api.dockerContainers(clientFor(server)) }?.let { containers = it; err = null }
        } else {
            images = null
            apiGuard(onError = { err = it.message }) { Api.dockerImages(clientFor(server)) }?.let { images = it; err = null }
        }
    }

    Column(Modifier.fillMaxSize().background(MaterialTheme.colorScheme.background)) {
        PageHeader(
            "Docker",
            overview?.let { o ->
                if (!o.installed) "引擎未安装"
                else {
                    val ver = jstr(o.version, "Version")
                    if (ver.isBlank()) "容器 / 镜像管理 · 运行 ${o.running} · 停止 ${o.stopped} · 镜像 ${o.images}"
                    else "引擎 $ver · 运行 ${o.running} · 停止 ${o.stopped} · 镜像 ${o.images}"
                }
            } ?: "容器 / 镜像管理",
        ) {
            IconButton(onClick = { reload++ }) { Icon(Icons.Outlined.Refresh, "刷新", tint = MaterialTheme.colorScheme.onSurfaceVariant) }
        }
        Column(Modifier.padding(horizontal = 14.dp)) {
            if (busy) {
                LinearProgressIndicator(
                    Modifier.fillMaxWidth().padding(top = 2.dp).height(2.dp),
                    color = MaterialTheme.colorScheme.primary,
                    trackColor = MaterialTheme.colorScheme.surfaceVariant,
                )
            }
            ErrorBanner(err)
            Spacer(Modifier.height(4.dp))
        }

        val ov = overview
        if (ov != null && !ov.installed) {
            // 未安装：引导卡
            Column(Modifier.padding(horizontal = 16.dp)) {
                BankCard {
                    Column(
                        Modifier.fillMaxWidth().padding(horizontal = 24.dp, vertical = 30.dp),
                        horizontalAlignment = Alignment.CenterHorizontally,
                    ) {
                        Box(
                            Modifier.size(64.dp).background(MaterialTheme.colorScheme.primary.copy(alpha = 0.12f), RoundedCornerShape(20.dp)),
                            contentAlignment = Alignment.Center,
                        ) {
                            Icon(Icons.Outlined.ViewInAr, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(32.dp))
                        }
                        Spacer(Modifier.height(14.dp))
                        Text("Docker 未安装", fontWeight = FontWeight.SemiBold, fontSize = 16.sp)
                        Spacer(Modifier.height(4.dp))
                        Text(
                            "前往软件商店安装 Docker 引擎后，\n即可在此管理容器与镜像",
                            fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant,
                            lineHeight = 18.sp,
                        )
                        Spacer(Modifier.height(16.dp))
                        Button(
                            onClick = { Router.push(Router.Route.AppStore(server)) },
                            shape = RoundedCornerShape(11.dp),
                        ) {
                            Icon(Icons.Outlined.Download, null, modifier = Modifier.size(16.dp))
                            Spacer(Modifier.width(6.dp))
                            Text("去软件商店安装", fontSize = 13.sp, fontWeight = FontWeight.SemiBold)
                        }
                    }
                }
            }
        } else {
            // 概览统计 + 分段器 + 搜索
            Column(Modifier.padding(horizontal = 14.dp)) {
                ov?.let { o ->
                    PanelCard {
                        FinStatBar(
                            listOf(
                                Triple(o.running.toString(), "运行中", OkGreen),
                                Triple(o.stopped.toString(), "已停止", IdleGray),
                                Triple(o.images.toString(), "镜像", InfoSky),
                            ),
                        )
                    }
                    Spacer(Modifier.height(10.dp))
                }
                Segmented(listOf("容器", "镜像"), if (tab == "容器") 0 else 1, onSelect = { tab = if (it == 0) "容器" else "镜像" })
                Spacer(Modifier.height(10.dp))
                SearchField(query, { query = it }, if (tab == "容器") "搜索容器名 / 镜像" else "搜索镜像仓库")
                Spacer(Modifier.height(10.dp))
            }

            if (tab == "容器") {
                val q = query.trim().lowercase()
                val list = containers?.filter { c ->
                    val n = jstr(c, "Names").removePrefix("/").lowercase()
                    val img = jstr(c, "Image").lowercase()
                    q.isBlank() || n.contains(q) || img.contains(q)
                }
                LazyColumn(
                    Modifier.fillMaxSize().padding(horizontal = 16.dp),
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    when {
                        list == null -> item { LoadingView() }
                        list.isEmpty() -> item { EmptyView(if (query.isBlank()) "没有容器" else "没有匹配的容器") }
                        else -> items(list) { c -> ContainerCard(c, server, busy, onViewLogs = { viewLogs(it) }, onAction = { act(it) }) }
                    }
                }
            } else {
                LazyColumn(
                    Modifier.fillMaxSize().padding(horizontal = 16.dp),
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    item {
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            Button(
                                onClick = { pullOpen = true; pullOut = null },
                                shape = RoundedCornerShape(11.dp),
                                contentPadding = PaddingValues(horizontal = 14.dp, vertical = 6.dp),
                            ) {
                                Icon(Icons.Outlined.Download, null, modifier = Modifier.size(15.dp))
                                Spacer(Modifier.width(6.dp))
                                Text("拉取镜像", fontSize = 13.sp, fontWeight = FontWeight.SemiBold)
                            }
                            OutlinedButton(
                                enabled = !busy,
                                onClick = { pruneConfirm = true },
                                shape = RoundedCornerShape(11.dp),
                                contentPadding = PaddingValues(horizontal = 14.dp, vertical = 6.dp),
                            ) {
                                Icon(Icons.Outlined.CleaningServices, null, modifier = Modifier.size(15.dp))
                                Spacer(Modifier.width(6.dp))
                                Text("清理悬空镜像", fontSize = 13.sp)
                            }
                        }
                    }
                    pullOut?.let { out ->
                        item { CodeBlock(out.take(2500), height = 120.dp) }
                    }
                    val q = query.trim().lowercase()
                    val list = images?.filter { i ->
                        q.isBlank() || jstr(i, "Repository").lowercase().contains(q) || jstr(i, "Tag").lowercase().contains(q)
                    }
                    when {
                        list == null -> item { LoadingView() }
                        list.isEmpty() -> item { EmptyView(if (query.isBlank()) "没有镜像" else "没有匹配的镜像") }
                        else -> items(list) { i -> ImageCard(i) }
                    }
                }
            }
        }
    }

    logs?.let { (name, content) ->
        val clipboard = LocalClipboardManager.current
        // tail 输出本就是“最后 N 行”：超长截断时保留最新末尾 6000 字符，并提示已截断
        val shown = content.takeLast(6000)
        val truncated = content.length > 6000
        AlertDialog(
            onDismissRequest = { logs = null },
            title = { Text("日志 · $name") },
            text = {
                Column {
                    if (truncated) {
                        Text(
                            "日志过长已截断，仅显示最新 ${shown.length} 字符",
                            fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                        Spacer(Modifier.height(4.dp))
                    }
                    CodeBlock(shown, height = 360.dp)
                    Spacer(Modifier.height(4.dp))
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        TextButton(onClick = { clipboard.setText(AnnotatedString(shown)) }) { Text("复制日志") }
                    }
                }
            },
            confirmButton = { TextButton(onClick = { logs = null }) { Text("关闭") } },
        )
    }
    if (pullOpen) {
        AlertDialog(
            onDismissRequest = { pullOpen = false },
            title = { Text("拉取镜像") },
            text = {
                Column {
                    OutlinedTextField(value = pullImage, onValueChange = { pullImage = it }, label = { Text("镜像名，如 nginx:latest") }, modifier = Modifier.fillMaxWidth())
                    Spacer(Modifier.height(8.dp))
                    pullOut?.let { CodeBlock(it.take(3000), height = 200.dp) }
                }
            },
            confirmButton = {
                TextButton(enabled = pullImage.isNotBlank() && !busy, onClick = {
                    act {
                        val (ok, out) = Api.dockerPull(clientFor(server), pullImage.trim())
                        pullOut = (if (ok) "拉取成功\n" else "拉取失败\n") + out.take(2500)
                        if (ok) pullImage = ""
                    }
                }) { Text("拉取") }
            },
            dismissButton = { TextButton(onClick = { pullOpen = false }) { Text("关闭") } },
        )
    }

    // 清理悬空镜像确认：确认后才执行 prune（force=1，不可恢复）
    if (pruneConfirm) {
        AlertDialog(
            onDismissRequest = { pruneConfirm = false },
            title = { Text("清理悬空镜像？") },
            text = { Text("将删除全部悬空（dangling）镜像，操作不可恢复。") },
            confirmButton = {
                TextButton(onClick = {
                    pruneConfirm = false
                    act { pullOut = "清理完成\n" + Api.dockerPrune(clientFor(server)) }
                }) { Text("清理", color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { pruneConfirm = false }) { Text("取消") } },
        )
    }
}

/** 容器卡：状态点 + 名称 + 状态胶囊 + 镜像 + 端口胶囊 + 操作行。 */
@Composable
private fun ContainerCard(
    m: Map<String, JsonElement>,
    server: ServerInfo,
    busy: Boolean,
    onViewLogs: (String) -> Unit,
    onAction: (suspend () -> Unit) -> Unit,
) {
    val name = jstr(m, "Names").removePrefix("/")
    val state = jstr(m, "State")
    val running = state == "running"
    // 状态三分色：运行绿 / 暂停·重启琥珀 / 其余灰
    val stColor = when {
        running -> OkGreen
        state == "paused" || state == "restarting" -> WarnAmber
        else -> IdleGray
    }
    val ports = jstr(m, "Ports").split(',').map { it.trim() }.filter { it.isNotBlank() }
    // 删除容器需二次确认（危险操作）
    var confirmDel by remember { mutableStateOf(false) }
    BankCard(Modifier.clickable { onViewLogs(name) }) {
        Column(Modifier.padding(14.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                StatusDot(stColor, 9.dp)
                Spacer(Modifier.width(8.dp))
                Text(
                    name, fontWeight = FontWeight.SemiBold, fontSize = 15.sp,
                    modifier = Modifier.weight(1f), maxLines = 1, overflow = TextOverflow.Ellipsis,
                )
                TagChip(if (running) "运行中" else state.ifBlank { "未知" }, stColor)
            }
            Spacer(Modifier.height(7.dp))
            Text(
                jstr(m, "Image"),
                fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant, fontFamily = FontFamily.Monospace,
                maxLines = 1, overflow = TextOverflow.Ellipsis,
            )
            if (ports.isNotEmpty()) {
                Spacer(Modifier.height(7.dp))
                Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                    ports.take(2).forEach { p -> TagChip(p, SkyBlue, modifier = Modifier.weight(1f, fill = false)) }
                    if (ports.size > 2) TagChip("+${ports.size - 2}", IdleGray)
                }
            }
            Spacer(Modifier.height(10.dp))
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                if (running) {
                    ActionChip("停止", busy, icon = Icons.Outlined.StopCircle) { onAction { Api.dockerContainerAction(clientFor(server), name, "stop") } }
                    ActionChip("重启", busy, icon = Icons.Outlined.RestartAlt) { onAction { Api.dockerContainerAction(clientFor(server), name, "restart") } }
                } else {
                    ActionChip("启动", busy, icon = Icons.Outlined.PlayCircle) { onAction { Api.dockerContainerAction(clientFor(server), name, "start") } }
                }
                Spacer(Modifier.weight(1f))
                ActionChip("日志", busy) { onViewLogs(name) }
                ActionChip("删除", busy, danger = true, icon = Icons.Outlined.Delete) { confirmDel = true }
            }
        }
    }

    // 删除确认弹窗：确认后才执行强制删除（force remove）
    if (confirmDel) {
        AlertDialog(
            onDismissRequest = { confirmDel = false },
            title = { Text("删除容器 $name？") },
            text = { Text("将强制删除容器 $name（含运行中状态），容器内未持久化的数据将一并丢失。") },
            confirmButton = {
                TextButton(onClick = {
                    confirmDel = false
                    onAction { Api.dockerContainerAction(clientFor(server), name, "remove", force = true) }
                }) { Text("强制删除", color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { confirmDel = false }) { Text("取消") } },
        )
    }
}

/** 镜像卡：仓库名（mono）+ tag/大小胶囊。 */
@Composable
private fun ImageCard(m: Map<String, JsonElement>) {
    BankCard {
        Column(Modifier.padding(14.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Box(
                    Modifier.size(30.dp).background(SkyBlue.copy(alpha = 0.14f), RoundedCornerShape(9.dp)),
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(Icons.Outlined.ViewInAr, null, tint = SkyBlue, modifier = Modifier.size(16.dp))
                }
                Spacer(Modifier.width(10.dp))
                Text(
                    jstr(m, "Repository").ifBlank { "<none>" },
                    fontWeight = FontWeight.SemiBold, fontSize = 13.sp, fontFamily = FontFamily.Monospace,
                    modifier = Modifier.weight(1f), maxLines = 1, overflow = TextOverflow.Ellipsis,
                )
            }
            Spacer(Modifier.height(8.dp))
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                TagChip("tag ${jstr(m, "Tag").ifBlank { "-" }}", SkyBlue)
                TagChip(jstr(m, "Size").ifBlank { "-" }, Emerald)
            }
        }
    }
}

/** 小操作按钮（卡片内）：busy 时禁用防重复点击。 */
@Composable
fun ActionChip(label: String, busy: Boolean, danger: Boolean = false, icon: ImageVector? = null, action: () -> Unit) {
    OutlinedButton(
        enabled = !busy,
        onClick = action,
        shape = RoundedCornerShape(9.dp),
        contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
    ) {
        if (icon != null) {
            Icon(
                icon, null, modifier = Modifier.size(13.dp),
                tint = if (danger) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.primary,
            )
            Spacer(Modifier.width(4.dp))
        }
        Text(label, fontSize = 12.sp, color = if (danger) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.primary)
    }
}
