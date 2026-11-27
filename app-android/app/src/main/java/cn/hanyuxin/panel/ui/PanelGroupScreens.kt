// PanelGroupScreens.kt —— 1.3.0 面板组三页：审计日志 / 通知与存储 / 用户管理。
package cn.hanyuxin.panel.ui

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
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Switch
import androidx.compose.material3.Tab
import androidx.compose.material3.TabRow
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
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import cn.hanyuxin.panel.data.Api
import cn.hanyuxin.panel.data.AuditItem
import cn.hanyuxin.panel.data.NotifyEmailCfg
import cn.hanyuxin.panel.data.NotifyWebhookCfg
import cn.hanyuxin.panel.data.S3Cfg
import cn.hanyuxin.panel.data.ServerInfo
import cn.hanyuxin.panel.data.TermLogItem
import cn.hanyuxin.panel.data.UserItem
import cn.hanyuxin.panel.data.clientFor
import kotlinx.coroutines.launch

// ================= 审计日志 =================

@Composable
fun AuditScreen(server: ServerInfo) {
    val scope = rememberCoroutineScope()
    var tab by remember { mutableIntStateOf(0) }
    // AU-1：按 tab 各自持有列表，消除 List<Any> 强转崩溃链（响应错位写入不再可能）
    var opsItems by remember { mutableStateOf<List<AuditItem>?>(null) }
    var ttyItems by remember { mutableStateOf<List<TermLogItem>?>(null) }
    var total by remember { mutableIntStateOf(0) }
    var page by remember { mutableIntStateOf(1) }
    var loading by remember { mutableStateOf(true) }
    var err by remember { mutableStateOf<String?>(null) }
    // A1/M4：筛选输入本地态 + applied 快照态（查询时拷贝；翻页/换 tab 只用 applied）
    var fMethod by remember { mutableStateOf("") }
    var fPath by remember { mutableStateOf("") }
    var fUser by remember { mutableStateOf("") }
    var apMethod by remember { mutableStateOf("") }
    var apPath by remember { mutableStateOf("") }
    var apUser by remember { mutableStateOf("") }

    val client = clientFor(server)
    var reqId by remember { mutableIntStateOf(0) } // A2：请求序号守卫，旧响应不回写
    fun load() {
        loading = true; err = null
        val req = ++reqId
        val t = tab; val pg = page
        val m = apMethod; val p = apPath; val u = apUser
        scope.launch {
            if (t == 0) {
                val d = apiGuard(onError = { if (req == reqId) err = it.message }) { Api.auditOps(client, pg, 20, m, p, u) }
                if (req != reqId) return@launch // 旧响应：丢弃
                if (d != null) { opsItems = d.items; total = d.total.toInt(); err = null }
            } else {
                val d = apiGuard(onError = { if (req == reqId) err = it.message }) { Api.auditTty(client, pg, 20, u) }
                if (req != reqId) return@launch // 旧响应：丢弃
                if (d != null) { ttyItems = d.items; total = d.total.toInt(); err = null }
            }
            if (req == reqId) loading = false
        }
    }
    LaunchedEffect(tab, page) { load() }

    PageScaffold(title = "审计日志", onBack = { Router.pop() }) {
        TabRow(selectedTabIndex = tab) {
            // A3：换 tab 清 items + total 并立即置 loading，避免旧 total/空态闪烁
            Tab(tab == 0, onClick = { if (tab != 0) { tab = 0; page = 1; opsItems = null; ttyItems = null; total = 0; loading = true } }, text = { Text("操作日志") })
            Tab(tab == 1, onClick = { if (tab != 1) { tab = 1; page = 1; opsItems = null; ttyItems = null; total = 0; loading = true } }, text = { Text("终端命令") })
        }
        ErrorBanner(err)
        if (tab == 0) {
            Row(
                Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp),
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                SearchField(fMethod, { fMethod = it }, "方法（GET/POST…）", Modifier.weight(0.9f))
                SearchField(fPath, { fPath = it }, "路径（/api/…）", Modifier.weight(1.6f))
            }
            Row(
                Modifier.fillMaxWidth().padding(horizontal = 16.dp),
                horizontalArrangement = Arrangement.spacedBy(6.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                SearchField(fUser, { fUser = it }, "操作人", Modifier.weight(1f))
                ActionChip("查询", busy = loading) {
                    apMethod = fMethod; apPath = fPath; apUser = fUser
                    // A2：page!=1 时只翻页，由 LaunchedEffect 统一触发，消除双请求
                    if (page == 1) load() else page = 1
                }
            }
        } else {
            Row(
                Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp),
                horizontalArrangement = Arrangement.spacedBy(6.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                SearchField(fUser, { fUser = it }, "操作人", Modifier.weight(1f))
                ActionChip("查询", busy = loading) {
                    apMethod = fMethod; apPath = fPath; apUser = fUser
                    if (page == 1) load() else page = 1
                }
            }
        }
        LazyColumn(
            Modifier.fillMaxSize(),
            contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 16.dp, vertical = 8.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            item {
                Text(
                    "共 $total 条 · 第 $page 页",
                    fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            // loading 时不整表替换：仅插入一行加载指示，旧列表与分页条保留
            if (loading) {
                item {
                    Box(Modifier.fillMaxWidth().padding(vertical = 18.dp), contentAlignment = Alignment.Center) {
                        CircularProgressIndicator(Modifier.size(22.dp), strokeWidth = 2.dp)
                    }
                }
            }
            if (tab == 0) {
                val ops = opsItems
                if (!ops.isNullOrEmpty()) {
                    items(ops, key = { it.id }) { it ->
                        PanelCard {
                            Row(verticalAlignment = Alignment.CenterVertically) {
                                Text(
                                    "${it.method} ${it.status}",
                                    fontSize = 12.sp, fontWeight = FontWeight.SemiBold,
                                    color = if (it.method == "DELETE") MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.primary,
                                    modifier = Modifier.weight(1f),
                                )
                                Text(it.created_at?.take(19)?.replace('T', ' ') ?: "", fontSize = 10.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                            }
                            Text(it.path, fontSize = 12.sp, fontFamily = FontFamily.Monospace, maxLines = 1)
                            Text(
                                listOfNotNull(
                                    it.action?.takeIf { a -> a.isNotBlank() && a != it.method + " " + it.path },
                                    it.username, it.ip,
                                    it.cost_ms.takeIf { c -> c > 0 }?.let { c -> "${c}ms" },
                                ).joinToString(" · "),
                                fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    }
                } else if (!loading) item { EmptyView("暂无记录") }
            } else {
                val tty = ttyItems
                if (!tty.isNullOrEmpty()) {
                    items(tty, key = { it.id }) { it ->
                        PanelCard {
                            Text(
                                it.line, fontSize = 12.sp, fontFamily = FontFamily.Monospace,
                                color = MaterialTheme.colorScheme.onSurface, maxLines = 3,
                            )
                            Text(
                                listOfNotNull(it.username, it.created_at?.take(19)?.replace('T', ' ')).joinToString(" · "),
                                fontSize = 10.sp, color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    }
                } else if (!loading) item { EmptyView("暂无记录") }
            }
            if (total > 20) {
                item {
                    Row(
                        Modifier.fillMaxWidth().padding(vertical = 8.dp),
                        horizontalArrangement = Arrangement.Center,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        TextButton(enabled = page > 1 && !loading, onClick = { page-- }) { Text("上一页") }
                        Text("$page / ${(total + 19) / 20}", fontSize = 12.sp)
                        TextButton(enabled = page * 20 < total && !loading, onClick = { page++ }) { Text("下一页") }
                    }
                }
            }
        }
    }
}

// ================= 通知与存储 =================

@Composable
fun NotifyScreen(server: ServerInfo) {
    val scope = rememberCoroutineScope()
    var email by remember { mutableStateOf(NotifyEmailCfg()) }
    var toStr by remember { mutableStateOf("") }
    var hook by remember { mutableStateOf(NotifyWebhookCfg()) }
    var s3 by remember { mutableStateOf(S3Cfg()) }
    var loading by remember { mutableStateOf(true) }
    // NO-1：伪 toast 换 NoticeBar（成功绿/失败红，4 秒自动消失）
    var notice by remember { mutableStateOf<Notice?>(null) }
    // N1：任一配置加载失败 → ErrorBanner+重试；三卡保存/测试禁用，防默认配置覆盖服务器
    var loadErr by remember { mutableStateOf<String?>(null) }
    var reload by remember { mutableIntStateOf(0) }

    val client = clientFor(server)
    LaunchedEffect(reload) {
        loading = true
        loadErr = null
        apiGuard(onError = { loadErr = it.message ?: "加载失败" }) {
            val cfg = Api.notifyConfig(client)
            email = cfg.email
            toStr = cfg.email.to.joinToString(",")
            hook = cfg.webhook
        }
        apiGuard(onError = { loadErr = loadErr ?: (it.message ?: "加载失败") }) { s3 = Api.s3Config(client) }
        loading = false
    }

    PageScaffold(title = "通知与存储", onBack = { Router.pop() }) {
        if (loading) {
            Box(Modifier.fillMaxWidth().padding(40.dp), contentAlignment = Alignment.Center) { CircularProgressIndicator() }
            return@PageScaffold
        }
        loadErr?.let {
            Column(Modifier.padding(horizontal = 16.dp)) {
                ErrorBanner(it)
                Spacer(Modifier.height(6.dp))
                ActionChip("重试", busy = false) { reload++ }
            }
        }
        NoticeBar(notice, { notice = null }, Modifier.padding(horizontal = 16.dp))
        LazyColumn(
            Modifier.fillMaxSize(),
            contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 16.dp, vertical = 8.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            // ---- SMTP ----
            item {
                PanelCard {
                    Text("邮件通知 (SMTP)", fontWeight = FontWeight.SemiBold)
                    Spacer(Modifier.height(8.dp))
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Switch(email.enabled, { email = email.copy(enabled = it) })
                        Spacer(Modifier.width(8.dp))
                        Text("启用", fontSize = 13.sp)
                    }
                    LabeledField("SMTP 服务器", email.host) { email = email.copy(host = it) }
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        // 端口走 copy()：只改 State 持有对象内部字段不触发重组（M5/N2）
                        LabeledField("端口", email.port.toString(), modifier = Modifier.weight(1f)) { email = email.copy(port = it.toIntOrNull() ?: 465) }
                        Column {
                            Text("SSL", fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                            Switch(email.ssl, { email = email.copy(ssl = it) })
                        }
                    }
                    LabeledField("账号", email.user) { email = email.copy(user = it) }
                    LabeledField("密码/授权码", email.pass, isPassword = true) { email = email.copy(pass = it) }
                    LabeledField("发件人", email.from) { email = email.copy(from = it) }
                    LabeledField("收件人（逗号分隔）", toStr) { toStr = it }
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        // busy 兼作加载失败禁用：防默认配置覆盖服务器真实配置
                        ActionChip("保存并发送测试", busy = loadErr != null) {
                            scope.launch {
                                var ok = false
                                apiGuard(onError = { notice = Notice(it.message ?: "操作失败", isError = true) }) { Api.emailSave(client, email, toStr.split(",").map { x -> x.trim() }.filter { x -> x.isNotEmpty() }); Api.notifyTest(client, "email"); ok = true }
                                if (ok) notice = Notice("已发送，请查收")
                            }
                        }
                        ActionChip("保存", busy = loadErr != null) { scope.launch { var ok = false; apiGuard(onError = { notice = Notice(it.message ?: "操作失败", isError = true) }) { Api.emailSave(client, email, toStr.split(",").map { x -> x.trim() }.filter { x -> x.isNotEmpty() }); ok = true }; if (ok) notice = Notice("已保存") } }
                    }
                }
            }

            // ---- IM Webhook ----
            item {
                PanelCard {
                    Text("IM Webhook 通知", fontWeight = FontWeight.SemiBold)
                    Spacer(Modifier.height(8.dp))
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Switch(hook.enabled, { hook = hook.copy(enabled = it) })
                        Spacer(Modifier.width(8.dp))
                        Text("启用", fontSize = 13.sp)
                    }
                    LabeledField("类型", hook.type, supportingText = "合法值：dingtalk / wecom / feishu / generic / serverchan / bark / telegram") { hook = hook.copy(type = it) }
                    LabeledField("Webhook URL", hook.url) { hook = hook.copy(url = it) }
                    if (hook.type == "telegram") LabeledField("Chat ID", hook.chat_id ?: "") { hook = hook.copy(chat_id = it) }
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        ActionChip("保存并发送测试", busy = loadErr != null) {
                            scope.launch {
                                var ok = false
                                apiGuard(onError = { notice = Notice(it.message ?: "操作失败", isError = true) }) { Api.webhookSave(client, hook); Api.notifyTest(client, "webhook"); ok = true }
                                if (ok) notice = Notice("已发送")
                            }
                        }
                        ActionChip("保存", busy = loadErr != null) { scope.launch { var ok = false; apiGuard(onError = { notice = Notice(it.message ?: "操作失败", isError = true) }) { Api.webhookSave(client, hook); ok = true }; if (ok) notice = Notice("已保存") } }
                    }
                }
            }

            // ---- S3 ----
            item {
                PanelCard {
                    Text("S3 兼容对象存储", fontWeight = FontWeight.SemiBold)
                    Spacer(Modifier.height(8.dp))
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Switch(s3.enabled, { s3 = s3.copy(enabled = it) })
                        Spacer(Modifier.width(8.dp))
                        Text("启用", fontSize = 13.sp)
                    }
                    LabeledField("Endpoint", s3.endpoint) { s3 = s3.copy(endpoint = it) }
                    LabeledField("AccessKey", s3.access_key) { s3 = s3.copy(access_key = it) }
                    LabeledField("SecretKey", s3.secret_key, isPassword = true) { s3 = s3.copy(secret_key = it) }
                    LabeledField("桶名", s3.bucket) { s3 = s3.copy(bucket = it) }
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Switch(s3.use_ssl, { s3 = s3.copy(use_ssl = it) })
                        Spacer(Modifier.width(8.dp))
                        Text("HTTPS", fontSize = 13.sp)
                    }
                    LabeledField("前缀", s3.prefix) { s3 = s3.copy(prefix = it) }
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        ActionChip("保存并测试连通性", busy = loadErr != null) {
                            scope.launch {
                                var ok = false
                                apiGuard(onError = { notice = Notice(it.message ?: "操作失败", isError = true) }) { Api.s3Save(client, s3); Api.s3Test(client); ok = true }
                                if (ok) notice = Notice("桶连接正常")
                            }
                        }
                        ActionChip("保存", busy = loadErr != null) { scope.launch { var ok = false; apiGuard(onError = { notice = Notice(it.message ?: "操作失败", isError = true) }) { Api.s3Save(client, s3); ok = true }; if (ok) notice = Notice("已保存") } }
                    }
                }
            }
        }
    }
}

@Composable
private fun LabeledField(
    label: String,
    value: String,
    modifier: Modifier = Modifier.fillMaxWidth(),
    isPassword: Boolean = false,
    supportingText: String? = null,
    onValue: (String) -> Unit,
) {
    val st = supportingText
    Column(modifier.padding(vertical = 4.dp)) {
        Text(label, fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
        OutlinedTextField(
            value, onValue,
            modifier = Modifier.fillMaxWidth(),
            singleLine = true,
            visualTransformation = if (isPassword) PasswordVisualTransformation() else androidx.compose.ui.text.input.VisualTransformation.None,
            textStyle = MaterialTheme.typography.bodySmall,
            supportingText = if (st != null) ({ Text(st, fontSize = 10.sp, color = MaterialTheme.colorScheme.onSurfaceVariant) }) else null,
        )
    }
}

// ================= 用户管理 =================

private val ROLE_LABEL = mapOf("admin" to "管理员", "operator" to "操作员", "viewer" to "只读")

@Composable
fun UsersScreen(server: ServerInfo) {
    val scope = rememberCoroutineScope()
    var users by remember { mutableStateOf<List<UserItem>?>(null) }
    var busyId by remember { mutableStateOf<Long?>(null) }
    var err by remember { mutableStateOf<String?>(null) }
    // US-1：成功提示改 NoticeBar（绿色），不再走红色 ErrorBanner
    var notice by remember { mutableStateOf<Notice?>(null) }
    var createOpen by remember { mutableStateOf(false) }
    var editTarget by remember { mutableStateOf<UserItem?>(null) }
    var delTarget by remember { mutableStateOf<UserItem?>(null) }

    val client = clientFor(server)
    fun load() {
        scope.launch { apiGuard(onError = { err = it.message }) { users = Api.userList(client); err = null } }
    }
    LaunchedEffect(Unit) { load() }

    PageScaffold(title = "用户管理", onBack = { Router.pop() }) {
        Row(
            Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 4.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                "三角角色 RBAC · 禁止修改自身角色/删除自身",
                fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.weight(1f),
            )
            // 新建/编辑互斥：打开新建时清掉编辑目标
            IconButton(onClick = { editTarget = null; createOpen = true }) { Icon(Icons.Outlined.Add, "新建用户", tint = MaterialTheme.colorScheme.primary) }
        }
        ErrorBanner(err)
        NoticeBar(notice, { notice = null }, Modifier.padding(horizontal = 16.dp))
        val list = users
        if (list == null) {
            Box(Modifier.fillMaxWidth().padding(40.dp), contentAlignment = Alignment.Center) { CircularProgressIndicator() }
        } else {
            LazyColumn(
                Modifier.fillMaxSize(),
                contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 16.dp, vertical = 8.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                items(list, key = { it.id }) { u ->
                    PanelCard {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Column(Modifier.weight(1f)) {
                                Text(u.username, fontWeight = FontWeight.SemiBold)
                                Text(
                                    ROLE_LABEL[u.role] ?: u.role,
                                    fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                            // StatusPill 已删除，统一共享 TagChip
                            if (u.disabled) TagChip("已禁用", IdleGray) else TagChip("正常", OkGreen)
                            Spacer(Modifier.width(6.dp))
                            IconButton(onClick = { createOpen = false; editTarget = u }) { Icon(Icons.Outlined.Edit, "编辑", tint = MaterialTheme.colorScheme.primary) }
                            IconButton(onClick = { delTarget = u }) { Icon(Icons.Outlined.Delete, "删除", tint = MaterialTheme.colorScheme.error) }
                        }
                    }
                }
                if (list.isEmpty()) item { EmptyView("还没有用户") }
            }
        }
    }

    // 新建/编辑对话框
    if (createOpen || editTarget != null) {
        val editing = editTarget
        var username by remember { mutableStateOf(editing?.username ?: "") }
        var password by remember { mutableStateOf("") }
        var role by remember { mutableStateOf(editing?.role ?: "operator") }
        var disabled by remember { mutableStateOf(editing?.disabled ?: false) }
        var dialogErr by remember { mutableStateOf<String?>(null) } // US-3/M3：提交失败错误显示在对话框内
        AlertDialog(
            onDismissRequest = { createOpen = false; editTarget = null },
            title = { Text(if (editing != null) "编辑 ${editing.username}" else "新建用户") },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    ErrorBanner(dialogErr)
                    if (editing == null) OutlinedTextField(username, { username = it }, label = { Text("用户名") }, singleLine = true)
                    OutlinedTextField(
                        password, { password = it },
                        label = { Text(if (editing != null) "重置密码（留空不修改）" else "密码") },
                        singleLine = true,
                        visualTransformation = PasswordVisualTransformation(),
                    )
                    Text("角色", fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        FilterChip(role == "admin", { role = "admin" }, label = { Text("管理员") })
                        FilterChip(role == "operator", { role = "operator" }, label = { Text("操作员") })
                        FilterChip(role == "viewer", { role = "viewer" }, label = { Text("只读") })
                    }
                    if (editing != null) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Switch(disabled, { disabled = it })
                            Spacer(Modifier.width(8.dp))
                            Text(if (disabled) "已禁用登录" else "正常登录", fontSize = 13.sp)
                        }
                    }
                }
            },
            confirmButton = {
                // US-3：新建用户名/密码非空才可提交（本地校验 + 按钮禁用双保险）
                TextButton(
                    enabled = editing != null || (username.isNotBlank() && password.isNotBlank()),
                    onClick = {
                        if (editing == null && (username.isBlank() || password.isBlank())) {
                            dialogErr = "用户名与密码不能为空"
                            return@TextButton
                        }
                        scope.launch {
                            var ok = false
                            apiGuard(onError = { dialogErr = it.message ?: "保存失败" }) {
                                if (editing != null) {
                                    Api.userUpdate(client, editing.id, role.takeIf { it != editing.role }, password.takeIf { it.isNotBlank() }, disabled.takeIf { it != editing.disabled })
                                } else {
                                    Api.userCreate(client, username.trim(), password, role)
                                }
                                ok = true
                            }
                            if (ok) {
                                err = null
                                notice = Notice(if (editing != null) "已保存" else "已创建")
                                createOpen = false; editTarget = null
                                load()
                            }
                        }
                    },
                ) { Text(if (editing != null) "保存" else "创建") }
            },
            dismissButton = { TextButton(onClick = { createOpen = false; editTarget = null }) { Text("取消") } },
        )
    }

    // 删除确认（busyId 接入确认按钮 enabled，删除期间对话框保持、防连点）
    delTarget?.let { u ->
        AlertDialog(
            onDismissRequest = { if (busyId == null) delTarget = null },
            title = { Text("删除用户 ${u.username}") },
            text = { Text("确认删除该用户？该操作不可恢复。") },
            confirmButton = {
                TextButton(
                    enabled = busyId == null,
                    onClick = {
                        busyId = u.id
                        scope.launch {
                            var ok = false
                            apiGuard(onError = { err = it.message }) { Api.userDelete(client, u.id); ok = true }
                            busyId = null
                            if (ok) {
                                delTarget = null
                                err = null
                                notice = Notice("已删除")
                                load()
                            }
                        }
                    },
                ) { Text(if (busyId == u.id) "删除中…" else "删除", color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(enabled = busyId == null, onClick = { delTarget = null }) { Text("取消") } },
        )
    }
}
