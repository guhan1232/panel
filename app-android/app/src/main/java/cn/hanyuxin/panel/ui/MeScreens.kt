// MeScreens.kt —— 「我的」（系统设置：服务器信息/设备管理/生物识别锁/检查更新/退出）与消息中心。
package cn.hanyuxin.panel.ui

import android.content.Intent
import androidx.biometric.BiometricManager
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
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.FilterChip
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material.icons.outlined.Devices
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.outlined.Fingerprint
import androidx.compose.material.icons.outlined.Logout
import androidx.compose.material.icons.outlined.Notifications
import androidx.compose.material.icons.outlined.QrCodeScanner
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.SwapHoriz
import androidx.compose.material.icons.outlined.SystemUpdate
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.mutableIntStateOf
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
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.content.FileProvider
import cn.hanyuxin.panel.data.Api
import cn.hanyuxin.panel.data.PanelInfo
import cn.hanyuxin.panel.data.ServerInfo
import cn.hanyuxin.panel.data.ServerStore
import cn.hanyuxin.panel.data.SessionItem
import cn.hanyuxin.panel.data.UpdateInfo
import cn.hanyuxin.panel.data.clientFor
import java.io.File
import kotlinx.coroutines.launch

@Composable
fun MeScreen(server: ServerInfo) {
    val ctx = LocalContext.current
    val scope = rememberCoroutineScope()
    var info by remember(server.host) { mutableStateOf<PanelInfo?>(null) }
    var bio by remember { mutableStateOf(ServerStore.bioEnabled()) }
    var showDevices by remember { mutableStateOf(false) }
    var update by remember { mutableStateOf<UpdateInfo?>(null) }
    var checking by remember { mutableStateOf(false) }
    var panelName by remember { mutableStateOf("") }
    // ME-1：头卡信息加载失败 → ErrorBanner + 重试（retry 计数进 LaunchedEffect key）
    var infoErr by remember { mutableStateOf<String?>(null) }
    var infoRetry by remember { mutableIntStateOf(0) }
    var notice by remember { mutableStateOf<Notice?>(null) }
    // F1：应用内更新下载态（进度条 + 百分比；下载期间不可关闭对话框）
    var downloading by remember { mutableStateOf(false) }
    var dlPct by remember { mutableIntStateOf(-1) }
    var dlSent by remember { mutableStateOf(0L) }
    var dlError by remember { mutableStateOf<String?>(null) }

    LaunchedEffect(server.host, infoRetry) {
        infoErr = null
        apiGuard(onError = { infoErr = it.message ?: "加载失败" }) { Api.panelInfo(clientFor(server)) }?.let { info = it }
        apiGuard(onError = { infoErr = infoErr ?: (it.message ?: "加载失败") }) { Api.brandInfo(clientFor(server)) }?.let { panelName = it.name }
    }

    fun toast(s: String) = android.widget.Toast.makeText(ctx, s, android.widget.Toast.LENGTH_SHORT).show()

    fun toggleBio() {
        val bm = BiometricManager.from(ctx)
        val can = bm.canAuthenticate(BiometricManager.Authenticators.BIOMETRIC_WEAK or BiometricManager.Authenticators.DEVICE_CREDENTIAL)
        if (can != BiometricManager.BIOMETRIC_SUCCESS) {
            toast("设备未设置锁屏密码或指纹，无法开启")
        } else {
            bio = !bio
            ServerStore.setBioEnabled(bio)
            toast(if (bio) "生物识别锁已开启" else "生物识别锁已关闭")
        }
    }

    // NoticeBar：成功绿/失败红轻提示（安装包校验失败等），4 秒自动消失
    NoticeBar(notice, { notice = null }, Modifier.padding(horizontal = 16.dp, vertical = 6.dp))

    LazyColumn(
        Modifier.fillMaxSize(),
        contentPadding = PaddingValues(16.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        // 品牌渐变头卡：当前面板 + 版本/系统/协议徽标
        item {
            Box(
                Modifier
                    .fillMaxWidth()
                    .background(PanelBrandBrush, RoundedCornerShape(20.dp))
                    .padding(18.dp),
            ) {
                Column {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Box(
                            Modifier.size(44.dp).background(Color.White.copy(alpha = 0.18f), RoundedCornerShape(13.dp)),
                            contentAlignment = Alignment.Center,
                        ) {
                            Icon(Icons.Outlined.Dns, null, tint = Color.White, modifier = Modifier.size(24.dp))
                        }
                        Spacer(Modifier.width(12.dp))
                        Column {
                            Text(
                                server.name.ifBlank { server.host },
                                color = Color.White, fontWeight = FontWeight.Bold, fontSize = 16.sp,
                            )
                            Text(
                                server.host,
                                color = Color.White.copy(alpha = 0.8f), fontSize = 11.sp, fontFamily = FontFamily.Monospace,
                            )
                        }
                    }
                    Spacer(Modifier.height(12.dp))
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        HeroChip("v${info?.version?.ifBlank { null } ?: "…"}")
                        HeroChip(info?.let { "${it.os}/${it.arch}" } ?: "服务端")
                        HeroChip(if (info?.tls == true) "HTTPS" else "HTTP")
                    }
                }
            }
        }

        // ME-1：头卡信息加载失败 → 错误条 + 重试
        infoErr?.let { e ->
            item {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Box(Modifier.weight(1f)) { ErrorBanner(e) }
                    Spacer(Modifier.width(8.dp))
                    TextButton(onClick = { infoRetry++ }) { Text("重试") }
                }
            }
        }

        // 安全与设备
        item {
            SectionLabel("安全与设备")
            GroupCard {
                SettingsRow(
                    Icons.Outlined.Fingerprint, OkGreen,
                    "生物识别锁", "每次打开 APP 需指纹或锁屏凭据解锁",
                    chevron = false,
                    trailing = { Switch(checked = bio, onCheckedChange = { toggleBio() }) },
                    onClick = { toggleBio() },
                )
                GroupDivider()
                SettingsRow(Icons.Outlined.Devices, InfoSky, "登录设备", "查看与踢出在线会话") { showDevices = true }
            }
        }

        // 通用
        item {
            SectionLabel("通用")
            GroupCard {
                SettingsRow(Icons.Outlined.Settings, IdleGray, "系统设置", "面板名称 / 密码 / API Token") {
                    Router.push(Router.Route.Settings(server))
                }
                GroupDivider()
                SettingsRow(Icons.Outlined.Notifications, WarnAmber, "消息中心", "告警规则触发事件") {
                    Router.push(Router.Route.Alerts(server) { Router.pop() })
                }
                GroupDivider()
                SettingsRow(
                    Icons.Outlined.SystemUpdate, BrandGold,
                    "检查更新", "APP 自更新，保持与面板版本配套",
                    chevron = !checking,
                    trailing = if (checking) {
                        { CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp) }
                    } else null,
                ) {
                    checking = true
                    scope.launch {
                        apiGuard(onError = { toast(it.message ?: "检查失败") }) { Api.checkUpdate(server) }?.let { update = it }
                        checking = false
                    }
                }
                GroupDivider()
                SettingsRow(Icons.Outlined.QrCodeScanner, OkGreen, "扫码添加服务器", "扫 Web 登录页二维码") {
                    Router.push(Router.Route.Scanner(onQr = { handleScan(it) }, onClose = { Router.pop() }))
                }
            }
        }

        // 服务器
        item {
            SectionLabel("服务器")
            GroupCard {
                SettingsRow(Icons.Outlined.SwapHoriz, InfoSky, "切换服务器", "返回服务器列表，可免密切回") { Session.leave() }
            }
        }

        // 危险区：退出登录
        item {
            OutlinedButton(
                onClick = {
                    scope.launch {
                        // ME-2：服务端登出失败时如实提示（本地会话已清，服务端会话待过期自动失效）
                        var logoutOk = true
                        apiGuard(onError = { logoutOk = false }) { Api.logout(clientFor(server), server.host) }
                        Session.leave(clearToken = true)
                        toast(if (logoutOk) "已退出登录" else "本地已退出（服务器登出失败，会话将在过期后自动失效）")
                    }
                },
                modifier = Modifier.fillMaxWidth().height(46.dp),
                shape = RoundedCornerShape(13.dp),
                colors = ButtonDefaults.outlinedButtonColors(contentColor = MaterialTheme.colorScheme.error),
            ) {
                Icon(Icons.Outlined.Logout, null, modifier = Modifier.size(17.dp))
                Spacer(Modifier.width(6.dp))
                Text("退出登录", fontSize = 14.sp, fontWeight = FontWeight.Medium)
            }
        }

        item {
            Text(
                (panelName.ifBlank { "寒语馨面板" }) + " APP · Kotlin / Compose",
                fontSize = 11.sp,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.fillMaxWidth().padding(top = 2.dp),
                textAlign = androidx.compose.ui.text.style.TextAlign.Center,
            )
        }
    }

    if (showDevices) {
        DevicesDialog(server) { showDevices = false }
    }

    update?.let { u ->
        AlertDialog(
            onDismissRequest = { if (!downloading) update = null }, // 下载期间禁用关闭，必须等待
            title = { Text(if (u.has_update) "发现新版本 ${u.latest}" else "已是最新版本") },
            text = {
                Column {
                    Text("当前版本：${u.current.ifBlank { info?.version ?: "" }}", fontSize = 13.sp)
                    if (u.notes.isNotBlank()) {
                        Spacer(Modifier.height(6.dp))
                        Text(u.notes, fontSize = 13.sp)
                    }
                    if (downloading) {
                        // F1：应用内下载态——进度条 + 百分比（总长未知时显示已下载字节）
                        Spacer(Modifier.height(14.dp))
                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                            if (dlPct >= 0) {
                                LinearProgressIndicator(progress = { dlPct / 100f }, modifier = Modifier.weight(1f))
                            } else {
                                LinearProgressIndicator(modifier = Modifier.weight(1f))
                            }
                            Text(if (dlPct >= 0) "$dlPct%" else humanSize(dlSent), fontSize = 12.sp, fontWeight = FontWeight.Medium)
                        }
                        Spacer(Modifier.height(6.dp))
                        Text("正在下载安装包，请稍候…", fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                    dlError?.let {
                        Spacer(Modifier.height(8.dp))
                        Text(it, fontSize = 12.sp, color = DangerRed)
                    }
                }
            },
            confirmButton = {
                when {
                    downloading -> TextButton(onClick = {}, enabled = false) { Text("下载中…") }
                    u.has_update && u.apk_url.isNotBlank() -> TextButton(onClick = {
                        downloading = true
                        dlError = null
                        dlPct = -1
                        dlSent = 0
                        scope.launch {
                            val file = File(ctx.cacheDir, "apk/update-${u.latest}.apk")
                            val hex = apiGuard(onError = { dlError = it.message ?: "下载失败，请重试" }) {
                                Api.downloadApk(server, u.apk_url, file) { sent, total ->
                                    dlSent = sent
                                    dlPct = if (total > 0) ((sent * 100) / total).toInt().coerceIn(0, 100) else -1
                                }
                            }
                            downloading = false
                            if (hex == null) return@launch // 下载失败：对话框内已提示，可重试
                            val expect = u.sha256.trim()
                            if (expect.isNotBlank() && !hex.equals(expect, ignoreCase = true)) {
                                // 校验失败：NoticeBar 报错，不安装
                                update = null
                                notice = Notice("安装包 SHA256 校验失败，已取消安装", isError = true)
                            } else {
                                // 校验通过（或服务端未提供 sha256）：FileProvider 拉起系统安装器
                                update = null
                                val uri = FileProvider.getUriForFile(ctx, "cn.hanyuxin.panel.apk", file)
                                val intent = Intent(Intent.ACTION_INSTALL_PACKAGE)
                                    .setDataAndType(uri, "application/vnd.android.package-archive")
                                    .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_ACTIVITY_NEW_TASK)
                                ctx.startActivity(intent)
                            }
                        }
                    }) { Text(if (dlError != null) "重试下载" else "去下载") }
                    else -> TextButton(onClick = { update = null }) { Text("知道了") }
                }
            },
            dismissButton = if (u.has_update && !downloading) ({ TextButton(onClick = { update = null }) { Text("以后再说") } }) else null,
        )
    }
}

/** 头卡信息胶囊统一走 Components.HeroChip（银行风深蓝渐变卡徽标）。 */

@Composable
private fun DevicesDialog(server: ServerInfo, onDismiss: () -> Unit) {
    val scope = rememberCoroutineScope()
    var sessions by remember { mutableStateOf<List<SessionItem>?>(null) }
    var err by remember { mutableStateOf<String?>(null) }
    var reload by remember { mutableIntStateOf(0) }
    // DV-3：踢出单会话 per-item busy；退出其他设备全局 busy（SessionItem.id 为 String）
    var busyId by remember { mutableStateOf<String?>(null) }
    var busyAll by remember { mutableStateOf(false) }
    // DV-2：危险操作前确认
    var kickTarget by remember { mutableStateOf<SessionItem?>(null) }
    var confirmAll by remember { mutableStateOf(false) }

    LaunchedEffect(server.host, reload) {
        err = null
        apiGuard(onError = { err = it.message ?: "加载失败" }) { Api.sessions(clientFor(server)) }?.let { sessions = it }
    }

    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("登录设备") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                ErrorBanner(err)
                val list = sessions
                when {
                    list == null && err == null -> Row { CircularProgressIndicator(Modifier.height(20.dp).width(20.dp), strokeWidth = 2.dp) }
                    // DV-1：加载失败不再永久转圈，给重试
                    list == null -> TextButton(onClick = { reload++ }) { Text("重试") }
                    list.isEmpty() -> Text("没有在线会话")
                    else -> Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        Text("共 ${list.size} 个在线会话，点击可踢出", fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        LazyColumn(Modifier.heightIn(max = 280.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            items(list, key = { it.id }) { s ->
                                Card(
                                    shape = RoundedCornerShape(10.dp),
                                    colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceVariant),
                                    modifier = Modifier.fillMaxWidth().clickable(enabled = !s.current && busyId != s.id) {
                                        kickTarget = s
                                    },
                                ) {
                                    Column(Modifier.padding(10.dp)) {
                                        Row(verticalAlignment = Alignment.CenterVertically) {
                                            Text(
                                                if (s.client == "app") "APP · ${s.device_name.ifBlank { "Android" }}" else "Web",
                                                fontWeight = FontWeight.SemiBold, fontSize = 13.sp,
                                                color = if (s.client == "app") MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurface,
                                            )
                                            Spacer(Modifier.width(8.dp))
                                            if (s.current) TagChip("本机", InfoSky)
                                            if (busyId == s.id) {
                                                Spacer(Modifier.width(6.dp))
                                                CircularProgressIndicator(Modifier.size(12.dp), strokeWidth = 2.dp)
                                            }
                                        }
                                        Text("${s.ip} · ${s.expires}", fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                        Text(s.ua.take(50), fontSize = 10.sp, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1)
                                    }
                                }
                            }
                        }
                    }
                }
            }
        },
        confirmButton = {
            TextButton(enabled = !busyAll && busyId == null, onClick = { confirmAll = true }) { Text("退出其他设备") }
        },
        dismissButton = { TextButton(onClick = onDismiss) { Text("关闭") } },
    )

    // DV-2：踢出单个会话前确认
    kickTarget?.let { s ->
        AlertDialog(
            onDismissRequest = { kickTarget = null },
            title = { Text("踢出设备") },
            text = { Text("确认踢出「${if (s.client == "app") "APP · " + s.device_name.ifBlank { "Android" } else "Web"} · ${s.ip}」？该设备的登录会话将立即失效。") },
            confirmButton = {
                TextButton(onClick = {
                    kickTarget = null
                    busyId = s.id
                    scope.launch {
                        var ok = false
                        apiGuard(onError = { err = it.message ?: "操作失败" }) { Api.revokeSession(clientFor(server), s.id); ok = true }
                        busyId = null
                        if (ok) reload++ // 失败不重拉，err 已在弹窗顶部提示
                    }
                }) { Text("踢出", color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { kickTarget = null }) { Text("取消") } },
        )
    }

    // DV-2：退出其他设备前确认
    if (confirmAll) {
        AlertDialog(
            onDismissRequest = { confirmAll = false },
            title = { Text("退出其他设备") },
            text = { Text("确认退出其他所有设备？除本机外的全部登录会话将被立即登出。") },
            confirmButton = {
                TextButton(onClick = {
                    confirmAll = false
                    busyAll = true
                    scope.launch {
                        var ok = false
                        apiGuard(onError = { err = it.message ?: "操作失败" }) { Api.revokeOthers(clientFor(server)); ok = true }
                        busyAll = false
                        if (ok) reload++
                    }
                }) { Text("退出", color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { confirmAll = false }) { Text("取消") } },
        )
    }
}

@Composable
fun AlertsScreen(server: ServerInfo, onClose: () -> Unit) {
    val scope = rememberCoroutineScope()
    val client = clientFor(server)
    var tab by remember { mutableIntStateOf(0) }
    var rules by remember(server.host) { mutableStateOf<List<cn.hanyuxin.panel.data.AlertRule>?>(null) }
    var events by remember(server.host) { mutableStateOf<cn.hanyuxin.panel.data.AlertEventsPage?>(null) }
    var err by remember { mutableStateOf<String?>(null) }
    var reload by remember { mutableIntStateOf(0) }
    var createOpen by remember { mutableStateOf(false) }
    var editTarget by remember { mutableStateOf<cn.hanyuxin.panel.data.AlertRule?>(null) }
    var delTarget by remember { mutableStateOf<cn.hanyuxin.panel.data.AlertRule?>(null) }
    var busyId by remember { mutableStateOf<Long?>(null) }
    // AL-2：触发历史分页（首页 50 条，「加载更多」逐页追加）
    var eventsPage by remember(server.host) { mutableIntStateOf(1) }
    var eventsLoadingMore by remember { mutableStateOf(false) }

    LaunchedEffect(server.host, reload) {
        apiGuard(onError = { err = it.message }) {
            rules = Api.alertRules(client)
            events = Api.alertEvents(client)
        }
        eventsPage = 1
    }

    fun loadMoreEvents() {
        val cur = events ?: return
        if (eventsLoadingMore || cur.items.size >= cur.total) return
        eventsLoadingMore = true
        scope.launch {
            val next = eventsPage + 1
            val more = apiGuard(onError = { err = it.message }) { Api.alertEvents(client, next) }
            eventsLoadingMore = false
            if (more != null) {
                eventsPage = next
                events = cur.copy(items = cur.items + more.items, total = more.total)
                err = null
            }
        }
    }

    // 页头换 PageScaffold：统一返回键 + 状态栏避让；动作区保留刷新（onClose 保留参数兼容 Nav 装配）
    PageScaffold(title = "消息中心", onBack = { Router.pop() }, actions = {
        IconButton(onClick = { reload++ }) { Icon(Icons.Outlined.Refresh, "刷新") }
    }) {
        ErrorBanner(err)
        Segmented(listOf("告警规则", "触发历史"), tab, onSelect = { tab = it })
        Spacer(Modifier.height(8.dp))
        if (tab == 0) {
            Row(
                Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    "阈值规则每 30 秒评估一次",
                    fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.weight(1f),
                )
                IconButton(onClick = { createOpen = true }) { Icon(Icons.Outlined.Add, "新建规则", tint = MaterialTheme.colorScheme.primary) }
            }
            val rl = rules
            when {
                rl == null -> LoadingView()
                rl.isEmpty() -> EmptyView("还没有告警规则，点右上角 + 新建")
                else -> LazyColumn(
                    Modifier.fillMaxSize(),
                    contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 16.dp, vertical = 4.dp),
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    items(rl, key = { it.id }) { r ->
                        PanelCard {
                            Row(verticalAlignment = Alignment.CenterVertically) {
                                Column(Modifier.weight(1f)) {
                                    Text(r.name, fontWeight = FontWeight.SemiBold)
                                    Text(
                                        (METRIC_LABEL[r.metric] ?: r.metric) + " " + r.op + " " + r.threshold + " · 持续 " + r.duration_min + " 分 · 冷却 " + r.cooldown_min + " 分",
                                        fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    )
                                }
                                IconButton(onClick = { editTarget = r }) { Icon(Icons.Outlined.Edit, "编辑", tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(18.dp)) }
                                IconButton(onClick = { delTarget = r }) { Icon(Icons.Outlined.Delete, "删除", tint = MaterialTheme.colorScheme.error, modifier = Modifier.size(18.dp)) }
                                Switch(
                                    r.enabled,
                                    onCheckedChange = { _ ->
                                        busyId = r.id
                                        scope.launch {
                                            var ok = false
                                            apiGuard(onError = { err = it.message }) { Api.alertRuleToggle(client, r.id); ok = true }
                                            busyId = null
                                            if (ok) { err = null; reload++ } // 失败不重拉列表，onError 已提示
                                        }
                                    },
                                    enabled = busyId != r.id,
                                )
                            }
                        }
                    }
                }
            }
        } else {
            val p2 = events
            when {
                p2 == null -> LoadingView()
                p2.items.isEmpty() -> EmptyView("暂无告警事件")
                else -> LazyColumn(
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                    contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 16.dp),
                ) {
                    item { Text("已加载 ${p2.items.size} / 共 ${p2.total} 条", fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant) }
                    items(p2.items, key = { it.id }) { e ->
                        PanelCard {
                            Text(e.rule_name, fontWeight = FontWeight.SemiBold)
                            Text(
                                listOfNotNull(e.metric.takeIf { it.isNotBlank() }, e.value.takeIf { it.isNotBlank() }).joinToString(" = "),
                                fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                            if (e.message.isNotBlank()) Text(e.message, fontSize = 12.sp)
                            Text(e.created_at.take(19).replace('T', ' '), fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                    }
                    if (p2.items.size < p2.total) {
                        item {
                            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.Center) {
                                ActionChip("加载更多", busy = eventsLoadingMore) { loadMoreEvents() }
                            }
                        }
                    }
                }
            }
        }
    }

    if (createOpen || editTarget != null) {
        val editing = editTarget
        var name by remember { mutableStateOf(editing?.name ?: "") }
        var metric by remember { mutableStateOf(editing?.metric ?: "cpu") }
        var op by remember { mutableStateOf(editing?.op ?: ">") }
        var threshold by remember { mutableStateOf((editing?.threshold ?: 90.0).toString()) }
        var duration by remember { mutableStateOf((editing?.duration_min ?: 3).toString()) }
        var cooldown by remember { mutableStateOf((editing?.cooldown_min ?: 30).toString()) }
        var dialogErr by remember { mutableStateOf<String?>(null) } // AL-1：校验/提交错误就地显示，关闭即清
        AlertDialog(
            onDismissRequest = { createOpen = false; editTarget = null; dialogErr = null },
            title = { Text(if (editing != null) "编辑规则" else "新建告警规则") },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    ErrorBanner(dialogErr)
                    OutlinedTextField(name, { name = it }, label = { Text("规则名称") }, singleLine = true)
                    Text("监控指标", fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        FilterChip(metric == "cpu", { metric = "cpu" }, label = { Text("CPU") })
                        FilterChip(metric == "mem", { metric = "mem" }, label = { Text("内存") })
                        FilterChip(metric == "disk", { metric = "disk" }, label = { Text("磁盘") })
                        FilterChip(metric == "load1", { metric = "load1" }, label = { Text("负载") })
                    }
                    Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                        FilterChip(op == ">", { op = ">" }, label = { Text("大于") })
                        FilterChip(op == "<", { op = "<" }, label = { Text("小于") })
                        OutlinedTextField(threshold, { threshold = it }, label = { Text("阈值") }, singleLine = true, modifier = Modifier.weight(1f), keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal))
                    }
                    // AL-3：数字键盘 + 范围校验（0≤阈值≤100，持续/冷却 ≥1），非法不提交
                    OutlinedTextField(duration, { duration = it }, label = { Text("持续(分钟)") }, singleLine = true, keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number))
                    OutlinedTextField(cooldown, { cooldown = it }, label = { Text("冷却(分钟)") }, singleLine = true, keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number))
                }
            },
            confirmButton = {
                TextButton(onClick = {
                    // AL-3：本地范围校验，非法 dialogErr 提示、不提交
                    val name2 = name.trim()
                    val th = threshold.toDoubleOrNull()
                    val du = duration.toIntOrNull()
                    val cd = cooldown.toIntOrNull()
                    dialogErr = when {
                        name2.isBlank() -> "请填写规则名称"
                        th == null || th < 0.0 || th > 100.0 -> "阈值须为 0~100 的数字"
                        du == null || du < 1 -> "持续(分钟)须 ≥ 1"
                        cd == null || cd < 1 -> "冷却(分钟)须 ≥ 1"
                        else -> null
                    }
                    if (dialogErr != null) return@TextButton
                    val f = cn.hanyuxin.panel.data.AlertRule(
                        id = editing?.id ?: 0, name = name2, metric = metric, op = op,
                        threshold = th!!, duration_min = du!!, cooldown_min = cd!!,
                        node_id = editing?.node_id ?: 0,
                    )
                    scope.launch {
                        var ok = false
                        apiGuard(onError = { dialogErr = it.message ?: "保存失败" }) {
                            if (editing != null) Api.alertRuleUpdate(client, editing.id, f)
                            else Api.alertRuleCreateFull(client, f)
                            ok = true
                        }
                        if (ok) {
                            err = null
                            createOpen = false
                            editTarget = null
                            reload++
                        }
                    }
                }) { Text("保存") }
            },
            dismissButton = { TextButton(onClick = { createOpen = false; editTarget = null; dialogErr = null }) { Text("取消") } },
        )
    }

    delTarget?.let { r2 ->
        AlertDialog(
            onDismissRequest = { delTarget = null },
            title = { Text("删除规则 " + r2.name) },
            text = { Text("确认删除该告警规则？执行历史将保留。") },
            confirmButton = {
                TextButton(onClick = {
                    scope.launch {
                        var ok = false
                        apiGuard(onError = { err = it.message }) { Api.alertRuleDelete(client, r2.id); ok = true }
                        if (ok) { delTarget = null; reload++ }
                    }
                }) { Text("删除", color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { delTarget = null }) { Text("取消") } },
        )
    }
}

private val METRIC_LABEL = mapOf("cpu" to "CPU 使用率(%)", "mem" to "内存使用率(%)", "disk" to "磁盘使用率(%)", "load1" to "1分钟负载")
