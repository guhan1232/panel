// FirewallCertsScreen.kt —— 防火墙（状态/规则增删/同步/防扫描）+ SSL 证书（列表/删除/上传 PEM/HTTP-01 申请）。
package cn.clupanel.panel.ui

import androidx.compose.foundation.background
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
import androidx.compose.material.icons.outlined.VpnKey
import androidx.compose.material.icons.outlined.Security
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
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import cn.clupanel.panel.data.Api
import cn.clupanel.panel.data.CertInfo
import cn.clupanel.panel.data.FirewallRule
import cn.clupanel.panel.data.FirewallStatus
import cn.clupanel.panel.data.ServerInfo
import cn.clupanel.panel.data.clientFor
import kotlinx.coroutines.launch

// ============ 防火墙 ============

@Composable
fun FirewallScreen(server: ServerInfo) {
    val scope = rememberCoroutineScope()
    var status by remember { mutableStateOf<FirewallStatus?>(null) }
    var rules by remember { mutableStateOf<List<FirewallRule>?>(null) }
    var reload by remember { mutableStateOf(0) }
    var err by remember { mutableStateOf<String?>(null) }
    var busy by remember { mutableStateOf(false) }
    var addOpen by remember { mutableStateOf(false) }
    var confirmDel by remember { mutableStateOf<FirewallRule?>(null) }
    var proto by remember { mutableStateOf("tcp") }
    var ports by remember { mutableStateOf("") }
    var action by remember { mutableStateOf("accept") }
    var source by remember { mutableStateOf("") }
    var remark by remember { mutableStateOf("") }
    var syncConfirm by remember { mutableStateOf(false) }

    fun act(block: suspend () -> Unit) {
        if (busy) return
        busy = true
        scope.launch {
            // apiGuard：会话过期自动退登录；其余错误写 err 横幅，成功才刷新并清横幅
            apiGuard(onError = { err = it.message ?: "操作失败" }) { block() }?.let { reload++; err = null }
            busy = false
        }
    }

    LaunchedEffect(server.host, reload) {
        apiGuard(onError = { err = it.message }) { Api.fwStatus(clientFor(server)) }?.let { status = it }
        apiGuard(onError = { err = it.message }) { Api.fwRules(clientFor(server)) }?.let { rules = it }
    }

    Column(Modifier.fillMaxSize().background(MaterialTheme.colorScheme.background)) {
        PageHeader("防火墙", "端口规则与防扫描") {
            IconButton(onClick = { reload++ }) { Icon(Icons.Outlined.Refresh, "刷新", tint = MaterialTheme.colorScheme.onSurfaceVariant) }
        }
        status?.let { s ->
            PanelCard(Modifier.padding(bottom = 10.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Column(Modifier.weight(1f)) {
                        Text("防火墙（${s.tool}）", fontWeight = FontWeight.SemiBold)
                        Text(
                            if (s.enabled) "已启用" else "未启用",
                            fontSize = 12.sp, color = if (s.enabled) OkGreen else IdleGray,
                        )
                    }
                    Switch(checked = s.enabled, enabled = false, onCheckedChange = null) // 开关走系统工具安装/卸载，APP 只读展示
                }
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Column(Modifier.weight(1f)) { Text("防扫描", fontSize = 13.sp) }
                    Switch(checked = s.anti_scan, onCheckedChange = { act { Api.fwAntiScan(clientFor(server), it) } })
                }
            }
        }
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.padding(bottom = 8.dp)) {
            ActionChip("添加规则", busy) { addOpen = true; ports = ""; source = ""; remark = "" }
            ActionChip("同步到系统", busy) { syncConfirm = true }
        }
        Column(Modifier.padding(horizontal = 14.dp)) { ErrorBanner(err) }
        val list = rules
        when {
            list == null -> LoadingView()
            list.isEmpty() -> EmptyView("没有规则")
            else -> LazyColumn(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                items(list, key = { it.id }) { r ->
                    Column(Modifier.padding(horizontal = 14.dp)) {
                        PanelCard {
                            FinListRow(
                                Icons.Outlined.Security, if (r.action == "accept") OkGreen else DangerRed,
                                "${r.protocol.uppercase()} ${r.ports}",
                                listOfNotNull(
                                    if (r.action == "accept") "放行" else "拒绝",
                                    r.source.takeIf { it.isNotBlank() },
                                    r.remark.takeIf { it.isNotBlank() },
                                ).joinToString(" · ").ifBlank { "入站" },
                                trailing = { ActionChip("删除", busy, danger = true) { confirmDel = r } },
                            )
                        }
                    }
                }
            }
        }
    }

    if (addOpen) {
        AlertDialog(
            onDismissRequest = { addOpen = false },
            title = { Text("添加规则") },
            text = {
                Column {
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        listOf("tcp", "udp").forEach { p -> FilterSel(proto == p, onClick = { proto = p }) { Text(p.uppercase()) } }
                        Spacer(Modifier.weight(1f))
                        listOf("accept" to "放行", "deny" to "拒绝").forEach { (k, l) -> FilterSel(action == k, onClick = { action = k }) { Text(l) } }
                    }
                    Spacer(Modifier.height(8.dp))
                    OutlinedTextField(value = ports, onValueChange = { ports = it }, label = { Text("端口（如 80,443 或 8000-9000）") }, modifier = Modifier.fillMaxWidth())
                    OutlinedTextField(value = source, onValueChange = { source = it }, label = { Text("来源 IP/CIDR（可空）") }, modifier = Modifier.fillMaxWidth())
                    OutlinedTextField(value = remark, onValueChange = { remark = it }, label = { Text("备注（可空）") }, modifier = Modifier.fillMaxWidth())
                }
            },
            confirmButton = {
                TextButton(enabled = ports.isNotBlank() && !busy, onClick = {
                    act {
                        Api.fwAddRule(clientFor(server), proto, ports.trim(), action, source.trim(), remark.trim())
                        addOpen = false
                    }
                }) { Text("添加") }
            },
            dismissButton = { TextButton(onClick = { addOpen = false }) { Text("取消") } },
        )
    }
    confirmDel?.let { r ->
        AlertDialog(
            onDismissRequest = { confirmDel = null },
            title = { Text("删除规则") },
            text = { Text("删除 ${r.protocol.uppercase()} ${r.ports}？同步前系统防火墙规则保持不变。") },
            confirmButton = {
                TextButton(onClick = { act { Api.fwDeleteRule(clientFor(server), r.id); confirmDel = null } }) { Text("删除", color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { confirmDel = null }) { Text("取消") } },
        )
    }
    if (syncConfirm) {
        AlertDialog(
            onDismissRequest = { syncConfirm = false },
            title = { Text("同步到系统") },
            text = { Text("将把面板内规则同步写入系统防火墙（${status?.tool ?: "系统工具"}），同步后以系统实际生效规则为准。规则误配可能导致 SSH 等服务不可达，请先核对规则再执行。") },
            confirmButton = {
                TextButton(onClick = { syncConfirm = false; act { Api.fwSync(clientFor(server)) } }) { Text("同步", color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { syncConfirm = false }) { Text("取消") } },
        )
    }
}

/** 双态选择小胶囊（FilterChip 简化封装）。 */
@Composable
private fun FilterSel(selected: Boolean, onClick: () -> Unit, label: @Composable () -> Unit) {
    androidx.compose.material3.FilterChip(selected = selected, onClick = onClick, label = label)
}

/** 证书剩余天数阈值着色：≤15 红 / ≤30 琥珀 / 其余绿。 */
private fun daysLeftColor(days: Int): Color = when {
    days <= 15 -> DangerRed
    days <= 30 -> WarnAmber
    else -> OkGreen
}

// ============ SSL 证书 ============

@Composable
fun CertsScreen(server: ServerInfo) {
    val scope = rememberCoroutineScope()
    val ctx = LocalContext.current
    var certs by remember { mutableStateOf<List<CertInfo>?>(null) }
    var reload by remember { mutableStateOf(0) }
    var err by remember { mutableStateOf<String?>(null) }
    var busy by remember { mutableStateOf(false) }
    var issueOpen by remember { mutableStateOf(false) }
    var domains by remember { mutableStateOf("") }
    var email by remember { mutableStateOf("") }
    var issueOut by remember { mutableStateOf<String?>(null) }
    var confirmDel by remember { mutableStateOf<CertInfo?>(null) }
    var uploadOpen by remember { mutableStateOf(false) }
    var upCert by remember { mutableStateOf("") }
    var upKey by remember { mutableStateOf("") }

    fun act(block: suspend () -> Unit) {
        if (busy) return
        busy = true
        scope.launch {
            // apiGuard：会话过期自动退登录；其余错误写 err 横幅，成功才刷新并清横幅
            apiGuard(onError = { err = it.message ?: "操作失败" }) { block() }?.let { reload++; err = null }
            busy = false
        }
    }

    LaunchedEffect(server.host, reload) {
        apiGuard(onError = { err = it.message }) { Api.certs(clientFor(server)) }?.let { certs = it }
    }

    Column(Modifier.fillMaxSize().background(MaterialTheme.colorScheme.background)) {
        PageHeader("SSL 证书", "Let's Encrypt HTTP-01 · 剩余 <30 天自动续期") {
            IconButton(onClick = { reload++ }) { Icon(Icons.Outlined.Refresh, "刷新", tint = MaterialTheme.colorScheme.onSurfaceVariant) }
        }
        Column(Modifier.padding(horizontal = 14.dp)) {
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.padding(bottom = 8.dp)) {
                ActionChip("申请证书", busy) { issueOpen = true; issueOut = null }
                ActionChip("上传证书", busy) { uploadOpen = true }
            }
            ErrorBanner(err)
        }
        val list = certs
        when {
            list == null -> LoadingView()
            list.isEmpty() -> EmptyView("没有证书")
            else -> LazyColumn(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                items(list, key = { it.domain }) { c ->
                    Column(Modifier.padding(horizontal = 14.dp)) {
                        PanelCard {
                            FinListRow(
                                Icons.Outlined.VpnKey, BrandGold,
                                c.domain,
                                "到期 ${c.not_after.take(10)} · 剩 ${c.days_left} 天 · ${if (c.source == "acme") "ACME" else "上传"}",
                                trailing = {
                                    // 剩余天数阈值着色：≤15 红 / ≤30 琥珀 / 其余绿
                                    BankTagChip("剩 ${c.days_left} 天", daysLeftColor(c.days_left))
                                    Spacer(Modifier.width(6.dp))
                                    ActionChip("删除", busy, danger = true) { confirmDel = c }
                                },
                            )
                        }
                    }
                }
            }
        }
    }

    if (issueOpen) {
        AlertDialog(
            onDismissRequest = { issueOpen = false },
            title = { Text("申请证书（HTTP-01）") },
            text = {
                Column {
                    OutlinedTextField(value = domains, onValueChange = { domains = it }, label = { Text("域名（多个用逗号分隔）") }, modifier = Modifier.fillMaxWidth())
                    Spacer(Modifier.height(6.dp))
                    OutlinedTextField(value = email, onValueChange = { email = it }, label = { Text("邮箱") }, modifier = Modifier.fillMaxWidth())
                    Spacer(Modifier.height(8.dp))
                    issueOut?.let { Text(it.take(2500), fontSize = 11.sp, fontFamily = androidx.compose.ui.text.font.FontFamily.Monospace, modifier = Modifier.height(180.dp)) }
                    Text("域名需已解析到本服务器且 80 端口可访问", fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            },
            confirmButton = {
                TextButton(enabled = domains.isNotBlank() && email.contains("@") && !busy, onClick = {
                    act {
                        val list = domains.split(",", "，").map { it.trim() }.filter { it.isNotBlank() }
                        val d = Api.certIssue(clientFor(server), list, email.trim())
                        issueOut = "签发成功：${d["domain"]}\n证书目录：${d["dir"]}"
                        domains = ""; email = ""
                    }
                }) { Text("申请") }
            },
            dismissButton = { TextButton(onClick = { issueOpen = false }) { Text("关闭") } },
        )
    }
    if (uploadOpen) {
        AlertDialog(
            onDismissRequest = { uploadOpen = false },
            title = { Text("上传证书") },
            text = {
                Column {
                    OutlinedTextField(value = upCert, onValueChange = { upCert = it }, label = { Text("证书 PEM（-----BEGIN CERTIFICATE 开头）") }, modifier = Modifier.fillMaxWidth(), minLines = 4)
                    Spacer(Modifier.height(6.dp))
                    OutlinedTextField(value = upKey, onValueChange = { upKey = it }, label = { Text("私钥 PEM（-----BEGIN 开头）") }, modifier = Modifier.fillMaxWidth(), minLines = 4)
                    Spacer(Modifier.height(6.dp))
                    Text("分别粘贴证书与私钥的 PEM 原文，上传后立即生效", fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            },
            confirmButton = {
                TextButton(enabled = upCert.isNotBlank() && upKey.isNotBlank() && !busy, onClick = {
                    act {
                        Api.certUpload(clientFor(server), upCert.trim(), upKey.trim())
                        uploadOpen = false; upCert = ""; upKey = ""
                        android.widget.Toast.makeText(ctx, "证书上传成功", android.widget.Toast.LENGTH_SHORT).show()
                    }
                }) { Text("上传") }
            },
            dismissButton = { TextButton(onClick = { uploadOpen = false }) { Text("取消") } },
        )
    }
    confirmDel?.let { c ->
        AlertDialog(
            onDismissRequest = { confirmDel = null },
            title = { Text("删除证书") },
            text = { Text("删除 ${c.domain}？已引用它的站点 HTTPS 将失效。") },
            confirmButton = {
                TextButton(onClick = { act { Api.certDelete(clientFor(server), c.domain); confirmDel = null } }) { Text("删除", color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { confirmDel = null }) { Text("取消") } },
        )
    }
}
