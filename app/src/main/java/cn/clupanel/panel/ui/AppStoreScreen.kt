// AppStoreScreen.kt —— 软件商店：模板安装（含参数表单）+ 已装应用管理（升级/卸载/强卸两段式）。
package cn.clupanel.panel.ui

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
import androidx.compose.material.icons.outlined.Build
import androidx.compose.material.icons.outlined.Code
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.Extension
import androidx.compose.material.icons.outlined.Language
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Storage
import androidx.compose.material.icons.outlined.Visibility
import androidx.compose.material.icons.outlined.VisibilityOff
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.FilledTonalButton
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
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import cn.clupanel.panel.data.Api
import cn.clupanel.panel.data.ApiException
import cn.clupanel.panel.data.AppInst
import cn.clupanel.panel.data.AppTemplate
import cn.clupanel.panel.data.ServerInfo
import cn.clupanel.panel.data.clientFor
import kotlinx.coroutines.launch

@Composable
fun AppStoreScreen(server: ServerInfo) {
    var tab by remember { mutableIntStateOf(0) }
    var reload by remember { mutableIntStateOf(0) }

    Column(Modifier.fillMaxSize().background(MaterialTheme.colorScheme.background)) {
        PageHeader("软件商店", "应用模板一键安装 · 已装应用统一管理") {
            IconButton(onClick = { reload++ }) { Icon(Icons.Outlined.Refresh, "刷新", tint = MaterialTheme.colorScheme.onSurfaceVariant) }
        }
        Column(Modifier.padding(horizontal = 14.dp)) {
            Segmented(listOf("应用模板", "已安装"), tab, onSelect = { tab = it })
            Spacer(Modifier.height(10.dp))
        }
        if (tab == 0) TemplatesTab(server, reload) else InstalledTab(server, reload, onReload = { reload++ })
    }
}

/** 模板类别 → 图标（key/kind 启发式）。 */
private fun kindIcon(kind: String): ImageVector = when {
    kind.contains("web") || kind.contains("site") -> Icons.Outlined.Language
    kind.contains("runtime") || kind.contains("lang") || kind.contains("php") -> Icons.Outlined.Code
    kind.contains("db") || kind.contains("data") || kind.contains("sql") -> Icons.Outlined.Storage
    kind.contains("tool") || kind.contains("sys") -> Icons.Outlined.Build
    else -> Icons.Outlined.Extension
}

/** 模板类别 → 语义色。 */
private fun kindTint(kind: String): Color = when {
    kind.contains("web") || kind.contains("site") -> SkyBlue
    kind.contains("runtime") || kind.contains("lang") || kind.contains("php") -> Emerald
    kind.contains("db") || kind.contains("data") || kind.contains("sql") -> Amber
    kind.contains("tool") || kind.contains("sys") -> Violet
    else -> BrandBlue
}

@Composable
private fun TemplatesTab(server: ServerInfo, reload: Int) {
    var templates by remember(server.host) { mutableStateOf<List<AppTemplate>?>(null) }
    var err by remember { mutableStateOf<String?>(null) }
    var installing by remember { mutableStateOf<AppTemplate?>(null) }
    var query by remember { mutableStateOf("") }

    LaunchedEffect(server.host, reload) {
        apiGuard(onError = { err = it.message }) { Api.templates(clientFor(server)) }?.let { templates = it; err = null }
    }

    Column(Modifier.fillMaxSize()) {
        Column(Modifier.padding(horizontal = 14.dp)) { SearchField(query, { query = it }, "搜索模板名称 / 类别") }
        Spacer(Modifier.height(8.dp))
        ErrorBanner(err)
        val list = templates
        when {
            list == null -> LoadingView()
            list.isEmpty() -> EmptyView("暂无模板")
            else -> {
                val q = query.trim().lowercase()
                val filtered = list.filter {
                    q.isBlank() || it.name.lowercase().contains(q) || it.key.lowercase().contains(q) ||
                        it.desc.lowercase().contains(q) || it.kind.lowercase().contains(q)
                }
                LazyColumn(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    if (filtered.isEmpty()) {
                        item { EmptyView("没有匹配「${query.trim()}」的模板") }
                    } else {
                        item {
                            Text(
                                "共 ${filtered.size} 个模板",
                                fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant,
                                modifier = Modifier.padding(horizontal = 14.dp),
                            )
                        }
                        items(filtered, key = { it.key }) { t ->
                            Column(Modifier.padding(horizontal = 14.dp)) {
                                PanelCard {
                                    FinListRow(
                                        kindIcon(t.kind), kindTint(t.kind),
                                        t.name,
                                        listOfNotNull(t.desc.takeIf { it.isNotBlank() }, t.default_version.ifBlank { null }).joinToString(" · "),
                                        trailing = {
                                            Button(
                                                onClick = { installing = t },
                                                shape = RoundedCornerShape(10.dp),
                                                contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 16.dp, vertical = 5.dp),
                                            ) {
                                                Text("安装", fontSize = 13.sp, fontWeight = FontWeight.SemiBold)
                                            }
                                        },
                                        onClick = { installing = t },
                                    )
                                }
                            }
                        }
                    }
                }
            }
        }
    }

    installing?.let { t -> InstallDialog(server, t, onDismiss = { installing = null }) }
}

@Composable
private fun InstallDialog(server: ServerInfo, tpl: AppTemplate, onDismiss: () -> Unit) {
    val scope = rememberCoroutineScope()
    var name by remember { mutableStateOf(tpl.key) }
    var params by remember(tpl.key) { mutableStateOf(tpl.params.associate { it.key to it.def }) }
    // 密码类参数（key 含 pass/pwd/secret/token/key 任一子串）：掩码显示，可切换明文
    var revealed by remember(tpl.key) { mutableStateOf(setOf<String>()) }
    var busy by remember { mutableStateOf(false) }
    var err by remember { mutableStateOf<String?>(null) }

    AlertDialog(
        onDismissRequest = { if (!busy) onDismiss() },
        title = { Text("安装 ${tpl.name}") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(tpl.desc, fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                OutlinedTextField(name, { name = it }, label = { Text("实例名（小写字母数字短横线）") }, modifier = Modifier.fillMaxWidth(), singleLine = true)
                tpl.params.forEach { p ->
                    val secret = listOf("pass", "pwd", "secret", "token", "key").any { p.key.lowercase().contains(it) }
                    val trailing: (@Composable () -> Unit)? = if (secret) {
                        {
                            IconButton(onClick = { revealed = if (p.key in revealed) revealed - p.key else revealed + p.key }) {
                                Icon(
                                    if (p.key in revealed) Icons.Outlined.VisibilityOff else Icons.Outlined.Visibility,
                                    if (p.key in revealed) "隐藏" else "显示",
                                )
                            }
                        }
                    } else null
                    OutlinedTextField(
                        params[p.key] ?: "", { params = params + (p.key to it) },
                        label = { Text(p.label + if (p.required) " * " else "") },
                        modifier = Modifier.fillMaxWidth(),
                        singleLine = true,
                        visualTransformation =
                            if (secret && p.key !in revealed) PasswordVisualTransformation() else VisualTransformation.None,
                        trailingIcon = trailing,
                    )
                }
                ErrorBanner(err)
                Text("安装为长任务，可在「已安装」页查看状态", fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        },
        confirmButton = {
            if (busy) CircularProgressIndicator(Modifier.height(20.dp).width(20.dp), strokeWidth = 2.dp)
            else Button(onClick = {
                val missing = tpl.params.firstOrNull { it.required && (params[it.key] ?: "").isBlank() }
                if (missing != null) { err = "请填写 ${missing.label}"; return@Button }
                // 实例名提交前本地校验：小写字母/数字开头，仅含小写字母、数字与短横线
                val finalName = name.trim().lowercase()
                if (!INSTANCE_NAME_RE.matches(finalName)) {
                    err = "实例名仅限小写字母、数字与短横线，且以字母或数字开头"; return@Button
                }
                busy = true; err = null
                scope.launch {
                    apiGuard(onError = { err = it.message ?: "安装请求失败" }) {
                        Api.installApp(clientFor(server), tpl.key, finalName, tpl.default_version, params)
                        err = null
                        onDismiss()
                    }
                    busy = false
                }
            }) { Text("开始安装") }
        },
        dismissButton = { TextButton(onClick = { if (!busy) onDismiss() }) { Text("取消") } },
    )
}

/** 应用显示名：name/app_key 均空的存量记录兜底。 */
private fun dispName(a: AppInst): String = a.name.ifBlank { a.app_key.ifBlank { "应用 #${a.id}" } }

/** 实例名约束：小写字母/数字开头，仅含小写字母、数字与短横线。 */
private val INSTANCE_NAME_RE = Regex("^[a-z0-9][a-z0-9-]*$")

@Composable
private fun InstalledTab(server: ServerInfo, reload: Int, onReload: () -> Unit) {
    val ctx = LocalContext.current
    val scope = rememberCoroutineScope()
    var apps by remember(server.host) { mutableStateOf<List<AppInst>?>(null) }
    var err by remember { mutableStateOf<String?>(null) }
    // 在途操作集合（不可变快照）：多行并发操作互不覆盖、互不清除
    var busyIds by remember { mutableStateOf<Set<Long>>(emptySet()) }
    var forceTarget by remember { mutableStateOf<AppInst?>(null) }
    var strongConfirm by remember { mutableStateOf<AppInst?>(null) }

    fun toast(s: String) = android.widget.Toast.makeText(ctx, s, android.widget.Toast.LENGTH_SHORT).show()

    LaunchedEffect(server.host, reload) {
        apiGuard(onError = { err = it.message }) { Api.installedApps(clientFor(server)) }?.let { apps = it; err = null }
    }

    Column(Modifier.fillMaxSize()) {
        Column(Modifier.padding(horizontal = 14.dp)) { ErrorBanner(err) }
        val list = apps
        when {
            list == null -> LoadingView()
            list.isEmpty() -> EmptyView("还没有安装应用，去「应用模板」页一键安装")
            else -> LazyColumn(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                item {
                    Text(
                        "已安装 ${list.size} 个应用",
                        fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.padding(horizontal = 14.dp),
                    )
                }
                items(list, key = { it.id }) { a ->
                    Column(Modifier.padding(horizontal = 14.dp)) {
                        PanelCard {
                            FinListRow(
                                kindIcon(a.kind), kindTint(a.kind),
                                dispName(a),
                                listOfNotNull(
                                    a.app_key.takeIf { it.isNotBlank() },
                                    a.kind.takeIf { it.isNotBlank() },
                                    a.version.takeIf { it.isNotBlank() },
                                ).joinToString(" · ") + if (a.tool) " · 工具" else "",
                                trailing = {
                                    if (a.id in busyIds) {
                                        CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp)
                                    } else {
                                        Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                                            FilledTonalButton(
                                                onClick = {
                                                    busyIds = busyIds + a.id
                                                    scope.launch {
                                                        apiGuard(onError = { toast(it.message ?: "升级失败") }) {
                                                            Api.upgradeApp(clientFor(server), a.id)
                                                            toast("升级任务已启动")
                                                            err = null
                                                        }
                                                        busyIds = busyIds - a.id; onReload()
                                                    }
                                                },
                                                shape = RoundedCornerShape(10.dp),
                                                contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 14.dp, vertical = 4.dp),
                                                colors = ButtonDefaults.filledTonalButtonColors(
                                                    containerColor = MaterialTheme.colorScheme.primaryContainer,
                                                    contentColor = MaterialTheme.colorScheme.onPrimaryContainer,
                                                ),
                                            ) { Text("升级", fontSize = 12.sp, fontWeight = FontWeight.SemiBold) }
                                            // 卸载：错误色圆形图标按钮
                                            Box(
                                                Modifier
                                                    .size(32.dp)
                                                    .background(MaterialTheme.colorScheme.error.copy(alpha = 0.14f), CircleShape)
                                                    .clickable { forceTarget = a },
                                                contentAlignment = Alignment.Center,
                                            ) {
                                                Icon(
                                                    Icons.Outlined.Delete, "卸载",
                                                    tint = MaterialTheme.colorScheme.error, modifier = Modifier.size(16.dp),
                                                )
                                            }
                                        }
                                    }
                                },
                            )
                        }
                    }
                }
            }
        }
    }

    forceTarget?.let { a ->
        AlertDialog(
            onDismissRequest = { forceTarget = null },
            title = { Text("卸载 ${dispName(a)}") },
            text = { Text("将卸载应用 ${dispName(a)}（${a.app_key.ifBlank { "未知类型" }}）。涉及面板依赖的应用会要求二次强制确认。") },
            confirmButton = {
                TextButton(onClick = {
                    busyIds = busyIds + a.id; forceTarget = null
                    scope.launch {
                        // apiGuard：401 回登录，其余错误进 err/toast
                        var needStrong = false
                        apiGuard(onError = { err = it.message; toast(it.message ?: "卸载失败") }) {
                            try {
                                Api.uninstallApp(clientFor(server), a.id, force = false, removeData = false)
                                toast("卸载任务已启动")
                                err = null
                            } catch (e: ApiException) {
                                // 面板依赖保护（v0.40.7）：仅 bizCode=400 且文案含 force 才进二段式强卸确认
                                if (e.bizCode == 400 && e.message?.contains("force", ignoreCase = true) == true) {
                                    err = e.message
                                    needStrong = true
                                } else throw e
                            }
                        }
                        if (needStrong) strongConfirm = a
                        busyIds = busyIds - a.id; onReload()
                    }
                }) { Text("卸载") }
            },
            dismissButton = { TextButton(onClick = { forceTarget = null }) { Text("取消") } },
        )
    }

    strongConfirm?.let { a ->
        AlertDialog(
            onDismissRequest = { strongConfirm = null; err = null },
            title = { Text("强制卸载 ${dispName(a)}？") },
            text = { Text(err ?: "面板正在使用该应用，强卸可能导致面板域名与网站无法访问。确认不受影响才继续。") },
            confirmButton = {
                TextButton(onClick = {
                    busyIds = busyIds + a.id; strongConfirm = null; err = null
                    scope.launch {
                        apiGuard(onError = { toast(it.message ?: "强卸失败") }) {
                            Api.uninstallApp(clientFor(server), a.id, force = true, removeData = false)
                            toast("强制卸载任务已启动")
                            err = null
                        }
                        busyIds = busyIds - a.id; onReload()
                    }
                }) { Text("强制卸载", color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { strongConfirm = null; err = null }) { Text("取消") } },
        )
    }
}
