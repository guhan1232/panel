// MeScreens.kt —— 「我的」（系统设置：服务器信息/设备管理/生物识别锁/检查更新/退出）与消息中心。
package cn.hanyuxin.panel.ui

import android.app.DownloadManager
import android.content.Context
import android.content.Intent
import androidx.core.content.FileProvider
import android.os.Environment
import android.widget.Toast
import android.net.Uri
import androidx.biometric.BiometricManager
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.statusBarsPadding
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
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.ui.draw.clip
import androidx.compose.material3.TabRow
import androidx.compose.material3.Tab
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.FilterChip
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material.icons.outlined.Devices
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.outlined.VpnKey
import androidx.compose.material.icons.outlined.Fingerprint
import androidx.compose.material.icons.outlined.Logout
import androidx.compose.material.icons.outlined.Notifications
import androidx.compose.material.icons.outlined.QrCodeScanner
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.SwapHoriz
import androidx.compose.material.icons.outlined.SystemUpdate
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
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
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import cn.hanyuxin.panel.data.Api
import cn.hanyuxin.panel.data.PanelInfo
import cn.hanyuxin.panel.data.ServerInfo
import cn.hanyuxin.panel.data.ServerStore
import cn.hanyuxin.panel.data.SessionItem
import cn.hanyuxin.panel.data.UpdateInfo
import cn.hanyuxin.panel.data.clientFor
import java.io.File
import java.security.MessageDigest
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

// 语义色别名（OkGreen/IdleGray 等由 Theme.kt 定义银行风色值；此处保留历史命名供各屏引用）。
internal val SkyBlue = InfoSky
internal val Amber = WarnAmber
internal val Violet = BrandGold
internal val Emerald = OkGreen
internal val Slate = IdleGray

@Composable
fun MeScreen(server: ServerInfo) {
    val ctx = LocalContext.current
    val scope = rememberCoroutineScope()
    var info by remember(server.host) { mutableStateOf<PanelInfo?>(null) }
    var bio by remember { mutableStateOf(ServerStore.bioEnabled()) }
    var showDevices by remember { mutableStateOf(false) }
    var show2FA by remember { mutableStateOf(false) }
    var twoFAEnabled by remember { mutableStateOf<Boolean?>(null) }
    val twoFAText = when (twoFAEnabled) { true -> "已启用"; false -> "未启用"; null -> "" }
    var update by remember { mutableStateOf<UpdateInfo?>(null) }
    var dlProgress by remember { mutableIntStateOf(-1) } // -1 未下载；0-99 下载中；100 校验中
    var checking by remember { mutableStateOf(false) }
    var panelName by remember { mutableStateOf("") }

    LaunchedEffect(Unit) {
        apiGuard(onError = {}) { twoFAEnabled = Api.twoFAStatus(clientFor(server)).enabled }
    }
    LaunchedEffect(server.host) {
        apiGuard { Api.panelInfo(clientFor(server)) }?.let { info = it }
        apiGuard { Api.brandInfo(clientFor(server)) }?.let { panelName = it.name }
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

    LazyColumn(
        Modifier.fillMaxSize(),
        contentPadding = PaddingValues(16.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        // 品牌渐变头卡（工行轻简风青绿头卡，圆角白卡节奏）：当前面板 + 版本/系统/协议徽标
        item {
            Box(
                Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(18.dp))
                    .background(PanelBrandBrush)                    .padding(start = 18.dp, end = 18.dp, top = 16.dp, bottom = 16.dp),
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
                                color = Color.White, fontWeight = FontWeight.Bold, fontSize = 17.sp,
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

        // 安全与设备（分组条 + 金融列表组）
        item {
            SectionBarLabel("安全与设备")
            GroupCard {
                SettingsRow(
                    Icons.Outlined.Fingerprint, OkGreen,
                    "生物识别锁", "每次打开 APP 需指纹或锁屏凭据解锁",
                    chevron = false,
                    trailing = { Switch(checked = bio, onCheckedChange = { toggleBio() }) },
                    onClick = { toggleBio() },
                )
                GroupDivider()
                SettingsRow(Icons.Outlined.VpnKey, DangerRed, "两因素验证（TOTP）", twoFAText) {
                    show2FA = true
                }
                GroupDivider()
                SettingsRow(Icons.Outlined.Devices, InfoSky, "登录设备", "查看与踢出在线会话") { showDevices = true }
            }
        }

        // 通用
        item {
            SectionBarLabel("通用")
            GroupCard {
                SettingsRow(Icons.Outlined.Settings, Slate, "系统设置", "面板名称 / 密码 / API Token") {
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
            SectionBarLabel("服务器")
            GroupCard {
                SettingsRow(Icons.Outlined.SwapHoriz, InfoSky, "切换服务器", "返回服务器列表，可免密切回") { Session.leave() }
            }
        }

        // 危险区：退出登录
        item {
            OutlinedButton(
                onClick = {
                    scope.launch {
                        apiGuard { Api.logout(clientFor(server), server.host) }
                        Session.leave(clearToken = true)
                        toast("已退出登录")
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
    if (show2FA) {
        TwoFADialog(
            client = clientFor(server),
            onDismiss = { show2FA = false; twoFAEnabled = null },
            onChanged = { twoFAEnabled = it },
            onScan = {
                // AlertDialog 会遮挡扫码页：先关对话框，扫码完成后再重开显示动态码
                show2FA = false
                Router.push(Router.Route.Scanner(
                    onQr = { Router.pop() },
                    onClose = { Router.pop(); show2FA = true },
                    onText = { raw ->
                        if (raw.startsWith("otpauth://totp/")) {
                            ServerStore.setTotpSecret(raw.substringAfter("secret=").substringBefore("&").trim())
                            Router.pop()
                            show2FA = true
                        }
                    },
                ))
            },
        )
    }

    update?.let { u ->
        AlertDialog(
            onDismissRequest = { update = null },
            title = { Text(if (u.has_update) "发现新版本 ${u.latest}" else "已是最新版本") },
            text = {
                Column {
                    Text("当前版本：${u.current.ifBlank { info?.version ?: "" }}", fontSize = 13.sp)
                    if (u.notes.isNotBlank()) {
                        Spacer(Modifier.height(6.dp))
                        Text(u.notes, fontSize = 13.sp)
                    }
                }
            },
            confirmButton = {
                when {
                    dlProgress >= 0 && dlProgress < 100 -> {
                        Column(horizontalAlignment = Alignment.CenterHorizontally) {
                            androidx.compose.material3.LinearProgressIndicator(progress = dlProgress / 100f, modifier = Modifier.fillMaxWidth(0.6f))
                            Spacer(Modifier.height(6.dp))
                            Text("下载中 $dlProgress%", fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                    }
                    dlProgress == 100 -> Text("校验中…", fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    u.has_update && u.apk_url.isNotBlank() -> TextButton(onClick = {
                        scope.launch(Dispatchers.IO) {
                            startAppUpdate(ctx, u.apk_url, u.latest, u.sha256, { dlProgress = it }, { ok ->
                                dlProgress = -1
                                if (ok) update = null
                            })
                        }
                    }) { Text("下载并安装") }
                    else -> TextButton(onClick = { update = null }) { Text("知道了") }
                }
            },
            dismissButton = if (u.has_update) ({ TextButton(onClick = { update = null }) { Text("以后再说") } }) else null,
        )
    }
}

/** 头卡上的半透明信息胶囊。 */
@Composable
private fun HeroChip(text: String) {
    Text(
        text,
        fontSize = 10.sp,
        fontWeight = FontWeight.SemiBold,
        color = Color.White,
        modifier = Modifier
            .background(Color.White.copy(alpha = 0.18f), RoundedCornerShape(7.dp))
            .padding(horizontal = 8.dp, vertical = 3.dp),
    )
}

@Composable
private fun DevicesDialog(server: ServerInfo, onDismiss: () -> Unit) {
    val scope = rememberCoroutineScope()
    var sessions by remember { mutableStateOf<List<SessionItem>?>(null) }
    var reload by remember { mutableStateOf(0) }
    var err by remember { mutableStateOf<String?>(null) }
    // DV-3：踢出单会话 per-item busy；退出其他设备全局 busy（SessionItem.id 为 String）
    var busyId by remember { mutableStateOf<String?>(null) }
    var busyAll by remember { mutableStateOf(false) }
    // DV-2：危险操作前确认
    var kickTarget by remember { mutableStateOf<SessionItem?>(null) }
    var confirmAll by remember { mutableStateOf(false) }

    LaunchedEffect(server.host, reload) {
        err = null
        apiGuard(onError = { err = it.message }) { Api.sessions(clientFor(server)) }?.let { sessions = it }
    }

    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("登录设备") },
        text = {
            val list = sessions
            when {
                list == null && err == null -> Row { CircularProgressIndicator(Modifier.height(20.dp).width(20.dp), strokeWidth = 2.dp) }
                // DV-1：加载失败不再永久转圈，显示错误 + 重试
                list == null -> Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    ErrorBanner(err)
                    TextButton(onClick = { reload++ }) { Text("重试") }
                }
                list.isEmpty() -> Text("没有在线会话")
                else -> Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    ErrorBanner(err)
                    Text("共 ${list.size} 个在线会话，点击可踢出", fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    LazyColumn(Modifier.height(280.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        items(list, key = { it.id }) { s ->
                            BankCard(Modifier.clickable(enabled = !s.current && busyId != s.id) {
                                kickTarget = s
                            }) {
                                Column(Modifier.padding(10.dp)) {
                                    Row(verticalAlignment = Alignment.CenterVertically) {
                                        Text(
                                            if (s.client == "app") "APP · ${s.device_name.ifBlank { "Android" }}" else "Web",
                                            fontWeight = FontWeight.SemiBold, fontSize = 13.sp,
                                            color = if (s.client == "app") MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurface,
                                        )
                                        Spacer(Modifier.width(8.dp))
                                        if (s.current) Text("（本机）", fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                        // DV-3：踢出中的会话显示小转圈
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
            text = { Text("确认退出除本机外的全部在线会话？这些设备的登录会话将立即失效。") },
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
            eventsPage = 1 // 首页成功后重置页码，与刚重置的列表保持一致
        }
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

    Column(Modifier.fillMaxSize()) {
        Row(Modifier.padding(16.dp), verticalAlignment = Alignment.CenterVertically) {
            Text("消息中心", style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.Bold, modifier = Modifier.weight(1f))
            IconButton(onClick = { reload++ }) { Icon(Icons.Outlined.Refresh, "刷新") }
            TextButton(onClick = onClose) { Text("关闭") }
        }
        ErrorBanner(err)
        Column(Modifier.padding(horizontal = 16.dp)) {
            Segmented(listOf("告警规则", "触发历史"), tab, onSelect = { tab = it })
        }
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
                                            apiGuard(onError = { err = it.message }) { Api.alertRuleToggle(client, r.id) }
                                            busyId = null
                                            reload++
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
                    item { Text("共 " + p2.total + " 条", fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant) }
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
                    // AL-2：还有更多历史时给出「加载更多」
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


// 更新下载/安装实现已迁至 ui/AppUpdate.kt（AppUpdater + startAppUpdate），供登录前后共用。

// ---- 两因素验证（TOTP）：状态 / 绑定（二维码 + 密钥 + 动态码）/ 解除 ----

/** OTP 链接二维码（zxing 生成矩阵 + Canvas 自绘，白底深块）。 */
@Composable
fun QrCodeImage(content: String, modifier: Modifier = Modifier) {
	val size = 240
	val matrix = remember(content) {
		com.google.zxing.qrcode.QRCodeWriter().encode(content, com.google.zxing.BarcodeFormat.QR_CODE, size, size)
	}
	Canvas(modifier.size(size.dp).background(Color.White, RoundedCornerShape(10.dp))) {
		val cell = size.toFloat() / matrix.width
		for (y in 0 until matrix.height) for (x in 0 until matrix.width) {
			if (matrix[x, y]) drawRect(Color(0xFF111827), topLeft = Offset(x * cell, y * cell), size = Size(cell, cell))
		}
	}
}

// ---- 两因素验证（TOTP）宝塔式：Web 显示二维码 → APP 扫码/粘贴 secret → APP 即验证器（显示动态码）----
@Composable
fun TwoFADialog(client: cn.hanyuxin.panel.data.PanelClient, onDismiss: () -> Unit, onChanged: (Boolean?) -> Unit, onScan: () -> Unit) {
	val scope = rememberCoroutineScope()
	var enabled by remember { mutableStateOf<Boolean?>(null) }
	var secret by remember { mutableStateOf(ServerStore.totpSecret()) }
	var pasteMode by remember { mutableStateOf(false) }
	var pasteText by remember { mutableStateOf("") }
	var code by remember { mutableStateOf("") }
	var password by remember { mutableStateOf("") }
	var busy by remember { mutableStateOf(false) }
	var err by remember { mutableStateOf<String?>(null) }
	LaunchedEffect(Unit) {
		apiGuard(onError = {}) { enabled = Api.twoFAStatus(client).enabled }
	}
	AlertDialog(
		onDismissRequest = onDismiss,
		title = { Text("两因素验证（TOTP）") },
		text = {
			Column(verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally, modifier = Modifier.fillMaxWidth()) {
				when {
					enabled == null -> CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp)
					enabled == true -> {
						Text(
							if (secret.isNotBlank()) "已启用。本机即验证器，动态码如下；登录面板时可直接使用。"
							else "已启用。动态码由绑定的验证器生成（本机未持有密钥）；如需在本机查看，请解除后重新绑定。",
							fontSize = 13.sp,
						)
						if (secret.isNotBlank()) {
							TotpCodeView(secret)
						}
						OutlinedTextField(password, { password = it }, label = { Text("输入登录密码以解除绑定") }, visualTransformation = androidx.compose.ui.text.input.PasswordVisualTransformation(), singleLine = true, modifier = Modifier.fillMaxWidth())
						err?.let { Text(it, color = MaterialTheme.colorScheme.error, fontSize = 12.sp) }
						Button(enabled = !busy && password.isNotBlank(), onClick = {
							busy = true
							scope.launch {
								apiGuard(onError = { err = it.message }) {
									Api.twoFADisable(client, password)
									ServerStore.setTotpSecret("")
									enabled = false
									onChanged(false)
									err = null
								}
								busy = false
							}
						}) { Text("解除绑定") }
					}
					secret.isNotBlank() -> {
						Text("密钥已就绪。以下为本机动态码，确认启用后登录面板时使用：", fontSize = 13.sp)
						TotpCodeView(secret)
						err?.let { Text(it, color = MaterialTheme.colorScheme.error, fontSize = 12.sp) }
						Button(enabled = !busy, onClick = {
							busy = true
							scope.launch {
								apiGuard(onError = { err = it.message }) {
									Api.twoFAEnable(client, secret, TotpCalculator.currentCode(secret))
									ServerStore.setTotpSecret(secret)
									enabled = true
									onChanged(true)
									err = null
								}
								busy = false
							}
						}) { Text("确认启用") }
					}
					else -> {
						Text("绑定后本机即验证器：登录面板时的动态码直接在本 APP 查看。", fontSize = 13.sp)
						Button(onClick = onScan, modifier = Modifier.fillMaxWidth()) { Text("扫码绑定（扫面板显示的二维码）") }
						TextButton(onClick = { pasteMode = true }, modifier = Modifier.fillMaxWidth()) { Text("手动粘贴密钥") }
						if (pasteMode) {
							OutlinedTextField(pasteText, { pasteText = it }, label = { Text("粘贴密钥（Base32）") }, singleLine = true, modifier = Modifier.fillMaxWidth())
							Button(enabled = pasteText.isNotBlank(), onClick = {
								secret = pasteText.trim().replace(" ", "").uppercase()
								pasteMode = false
							}, modifier = Modifier.fillMaxWidth()) { Text("确定") }
						}
						err?.let { Text(it, color = MaterialTheme.colorScheme.error, fontSize = 12.sp) }
					}
				}
			}
		},
		confirmButton = { TextButton(onClick = onDismiss) { Text("关闭") } },
	)

}

/** 动态码视图：6 位码（30 秒轮换）+ 剩余时间条。 */
@Composable
fun TotpCodeView(secret: String, modifier: Modifier = Modifier) {
	var code by remember(secret) { mutableStateOf(if (secret.isBlank()) "" else TotpCalculator.currentCode(secret)) }
	var remain by remember(secret) { mutableIntStateOf(30) }
	LaunchedEffect(secret) {
		while (true) {
			if (secret.isNotBlank()) code = TotpCalculator.currentCode(secret)
			remain = 30 - (System.currentTimeMillis() / 1000 % 30).toInt()
			delay(1000)
		}
	}
	Column(modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally) {
		Text(code, fontSize = 34.sp, fontWeight = FontWeight.Bold, fontFamily = FontFamily.Monospace, color = MaterialTheme.colorScheme.primary, letterSpacing = 4.sp)
		Text("${remain}s 后刷新", fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
		androidx.compose.material3.LinearProgressIndicator(
			progress = remain / 30f,
			modifier = Modifier.fillMaxWidth(0.7f).padding(top = 6.dp),
		)
	}
}

/** TOTP（RFC 6238，SHA1/6 位/30s）计算器。 */
object TotpCalculator {
	private const val ALPHABET = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"
	fun currentCode(secretBase32: String, timeSec: Long = System.currentTimeMillis() / 1000): String {
		return try {
			val clean = secretBase32.trim().replace(" ", "").uppercase()
			if (clean.length < 8) return "——————"
			var bits = ""
			for (c in clean) {
				val v = ALPHABET.indexOf(c)
				if (v < 0) return "——————" // 非法字符（非 Base32）
				bits += v.toString(2).padStart(5, '0')
			}
			val bytes = mutableListOf<Byte>()
			var i = 0
			while (i + 8 <= bits.length) {
				bytes.add(bits.substring(i, i + 8).toInt(2).toByte())
				i += 8
			}
			if (bytes.isEmpty()) return "——————"
			val counter = timeSec / 30
			val buf = ByteArray(8)
			for (k in 0 until 8) buf[k] = (counter shr ((7 - k) * 8)).toByte()
			val mac = javax.crypto.Mac.getInstance("HmacSHA1")
			mac.init(javax.crypto.spec.SecretKeySpec(bytes.toByteArray(), "HmacSHA1"))
			val digest = mac.doFinal(buf)
			val off = digest[digest.size - 1].toInt() and 0xf
			val bin = ((digest[off].toInt() and 0x7f) shl 24) or ((digest[off + 1].toInt() and 0xff) shl 16) or ((digest[off + 2].toInt() and 0xff) shl 8) or (digest[off + 3].toInt() and 0xff)
			(bin % 1_000_000).toString().padStart(6, '0')
		} catch (e: Exception) {
			"——————" // 任何异常一律显示占位符，绝不崩溃
		}
	}

/** 动态码视图：6 位码（30 秒轮换）+ 剩余时间条。空/无效密钥显示占位，绝不崩溃。 */
@Composable
fun TotpCodeView(secret: String, modifier: Modifier = Modifier) {
	var code by remember(secret) { mutableStateOf(if (secret.isBlank()) "------" else TotpCalculator.currentCode(secret)) }
	var remain by remember(secret) { mutableIntStateOf(30) }
	LaunchedEffect(secret) {
		while (true) {
			if (secret.isNotBlank()) code = TotpCalculator.currentCode(secret)
			remain = 30 - ((System.currentTimeMillis() / 1000) % 30).toInt()
			delay(1000)
		}
	}
	Column(modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally) {
		Text(code, fontSize = 34.sp, fontWeight = FontWeight.Bold, fontFamily = FontFamily.Monospace, color = MaterialTheme.colorScheme.primary, letterSpacing = 4.sp)
		Text("${remain}s 后刷新", fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
		androidx.compose.material3.LinearProgressIndicator(
			progress = remain / 30f,
			modifier = Modifier.fillMaxWidth(0.7f).padding(top = 6.dp),
		)
	}
}

/** OTP 链接二维码（zxing 生成矩阵 + Canvas 自绘，白底深块）。 */
@Composable
fun QrCodeImage(content: String, modifier: Modifier = Modifier) {
	val size = 240
	val matrix = remember(content) {
		com.google.zxing.qrcode.QRCodeWriter().encode(content, com.google.zxing.BarcodeFormat.QR_CODE, size, size)
	}
	Canvas(modifier.size(size.dp).background(Color.White, RoundedCornerShape(10.dp))) {
		val cell = size.toFloat() / matrix.width
		for (y in 0 until matrix.height) for (x in 0 until matrix.width) {
			if (matrix[x, y]) drawRect(Color(0xFF111827), topLeft = Offset(x * cell, y * cell), size = Size(cell, cell))
		}
	}
}
}
