// SettingsScreen.kt —— 1.3.0 系统设置：面板名称 / 修改管理员密码 / 开放 API Token。
package cn.hanyuxin.panel.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.background
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.ArrowBack
import androidx.compose.material.icons.outlined.Visibility
import androidx.compose.material.icons.outlined.VisibilityOff
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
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
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import cn.hanyuxin.panel.data.Api
import cn.hanyuxin.panel.data.ServerInfo
import cn.hanyuxin.panel.data.clientFor
import kotlinx.coroutines.launch

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SettingsScreen(server: ServerInfo) {
    val scope = rememberCoroutineScope()
    val client = clientFor(server)
    // 伪 Snackbar：Pair(是否失败, 文案)，成功绿 / 失败红（沿用 azapp 色常量）
    var snackbarHost by remember { mutableStateOf<Pair<Boolean, String>?>(null) }

    // 面板名称
    var panelName by remember { mutableStateOf("") }
    var savingName by remember { mutableStateOf(false) }

    // 修改密码
    var oldPwd by remember { mutableStateOf("") }
    var newPwd by remember { mutableStateOf("") }
    var confirmPwd by remember { mutableStateOf("") }
    var changingPwd by remember { mutableStateOf(false) }

    // 修改密码（ST-3：卡内报错）
    var pwdErr by remember { mutableStateOf<String?>(null) }

    // API Token
    var tokenEnabled by remember { mutableStateOf(false) }
    var tokenValue by remember { mutableStateOf("") }
    var tokenShown by remember { mutableStateOf(false) } // 默认遮蔽，眼睛切换
    var tokenBusy by remember { mutableStateOf(false) }
    var confirmReset by remember { mutableStateOf(false) } // ST-2：重置/生成前确认
    var confirmDisable by remember { mutableStateOf(false) } // ST-2：禁用前确认

    fun toast(s: String?, isError: Boolean = false) { snackbarHost = Pair(isError, s ?: "操作失败，请重试") }

    // 生成新 Token：首次启用直接执行；已有 Token 时由确认框调起（ST-2 重置确认）
    fun doGenerate() {
        scope.launch {
            tokenBusy = true
            apiGuard(onError = { toast(it.message, true) }) {
                tokenValue = Api.mcpTokenGenerate(client)
                tokenEnabled = true
                tokenShown = false // ST-5：生成成功默认遮蔽
                toast("Token 已生成")
            }
            tokenBusy = false
        }
    }

    LaunchedEffect(Unit) {
        apiGuard(onError = { toast(it.message, true) }) {
            val b = Api.brandInfo(client)
            panelName = b.name.trim()
        }
        apiGuard(onError = { toast(it.message, true) }) {
            val (en, tk) = Api.mcpTokenStatus(client)
            tokenEnabled = en
            tokenValue = tk
        }
    }

    Column(
        Modifier.fillMaxSize().background(MaterialTheme.colorScheme.background).verticalScroll(rememberScrollState()).padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        BankPageHeader(title = "系统设置", subtitle = "面板身份 / 密码 / API Token", trailing = {
            IconButton(onClick = { Router.pop() }) { Icon(Icons.Outlined.ArrowBack, "返回") }
        })
            snackbarHost?.let { (isErr, msg) ->
                Text(msg, color = if (isErr) MaterialTheme.colorScheme.error else OkGreen, fontSize = 12.sp)
            }

            // ---- 面板名称 ----
            PanelCard {
                Text("面板名称", fontWeight = FontWeight.SemiBold)
                Text(
                    "自定义侧栏与登录页显示的名称（1-40 字）；留空恢复默认「寒语馨面板」",
                    fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                Spacer(Modifier.height(8.dp))
                OutlinedTextField(panelName, { panelName = it }, singleLine = true, modifier = Modifier.fillMaxWidth())
                Spacer(Modifier.height(8.dp))
                Button(
                    enabled = !savingName,
                    onClick = {
                        scope.launch {
                            savingName = true
                            apiGuard(onError = { toast(it.message, true) }) {
                                val d = Api.panelNameSet(client, panelName.trim())
                                panelName = (d?.name ?: "").trim()
                                toast("面板名称已保存")
                            }
                            savingName = false
                        }
                    },
                ) { Text("保存名称") }
            }
        
            // ---- 修改管理员密码 ----
            PanelCard {
                Text("修改管理员密码", fontWeight = FontWeight.SemiBold)
                Text(
                    "新密码至少 8 位，修改后当前会话保持有效",
                    fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                Spacer(Modifier.height(8.dp))
                OutlinedTextField(oldPwd, { oldPwd = it }, label = { Text("原密码") }, singleLine = true, visualTransformation = PasswordVisualTransformation(), modifier = Modifier.fillMaxWidth())
                Spacer(Modifier.height(6.dp))
                OutlinedTextField(newPwd, { newPwd = it; pwdErr = null }, label = { Text("新密码") }, singleLine = true, visualTransformation = PasswordVisualTransformation(), modifier = Modifier.fillMaxWidth())
                Spacer(Modifier.height(6.dp))
                OutlinedTextField(confirmPwd, { confirmPwd = it }, label = { Text("确认密码") }, singleLine = true, visualTransformation = PasswordVisualTransformation(), modifier = Modifier.fillMaxWidth())
                ErrorBanner(pwdErr) // ST-3：卡内报错，不发请求
                Spacer(Modifier.height(8.dp))
                Button(
                    enabled = !changingPwd && oldPwd.isNotBlank() && newPwd.isNotBlank() && newPwd == confirmPwd,
                    onClick = {
                        // ST-3：新密码本地 ≥8 位校验
                        if (newPwd.length < 8) {
                            pwdErr = "新密码至少 8 位"
                            return@Button
                        }
                        pwdErr = null
                        scope.launch {
                            changingPwd = true
                            var ok = false
                            apiGuard(onError = { toast(it.message, true) }) { Api.changePassword(client, oldPwd, newPwd); ok = true }
                            if (ok) {
                                oldPwd = ""; newPwd = ""; confirmPwd = ""
                                toast("密码已修改")
                            }
                            changingPwd = false
                        }
                    },
                ) { Text("修改密码") }
            }

            // ---- 开放 API Token ----
            PanelCard {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text("开放 API Token", fontWeight = FontWeight.SemiBold, modifier = Modifier.weight(1f))
                    if (tokenEnabled) StatusPill("已启用", OkGreen) else StatusPill("未启用", IdleGray)
                }
                Text(
                    "供外部脚本直调面板 API（等效管理员权限，仅经 HTTPS 调用）",
                    fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                Spacer(Modifier.height(8.dp))
                if (tokenEnabled && tokenValue.isNotBlank()) {
                    Text(
                        if (tokenShown) tokenValue else tokenValue.take(6) + "••••••••",
                        fontSize = 12.sp, fontFamily = FontFamily.Monospace,
                    )
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                        // 眼睛切换明文/遮蔽
                        IconButton(onClick = { tokenShown = !tokenShown }, modifier = Modifier.size(30.dp)) {
                            Icon(
                                if (tokenShown) Icons.Outlined.VisibilityOff else Icons.Outlined.Visibility,
                                if (tokenShown) "隐藏" else "显示",
                                tint = MaterialTheme.colorScheme.onSurfaceVariant,
                                modifier = Modifier.size(17.dp),
                            )
                        }
                        // ST-6：原「重置后立即失效」假按钮改为纯说明文本
                        Text("重置后旧 Token 立即失效，客户端需更新", fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                }
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                    if (tokenBusy) CircularProgressIndicator(Modifier.width(22.dp).height(22.dp))
                    // ST-2：已有 Token 时重置需确认；首次生成直接执行
                    Button(enabled = !tokenBusy, onClick = { if (tokenEnabled) confirmReset = true else doGenerate() }) { Text(if (tokenEnabled) "重置 Token" else "生成 Token 启用") }
                    if (tokenEnabled) {
                        TextButton(enabled = !tokenBusy, onClick = { confirmDisable = true }) { Text("禁用", color = MaterialTheme.colorScheme.error) }
                    }
                }
            }
        }

    // ST-2：重置/生成 Token 前确认（影响所有外部脚本 / 客户端）
    if (confirmReset) {
        AlertDialog(
            onDismissRequest = { confirmReset = false },
            title = { Text(if (tokenEnabled) "重置 Token" else "生成并启用 Token") },
            text = { Text("重置将使当前 Token 立即失效，所有使用该 Token 的外部脚本 / 客户端将无法调用面板 API，需更新为新 Token。确认继续？") },
            confirmButton = {
                TextButton(onClick = {
                    confirmReset = false
                    doGenerate()
                }) { Text("确认") }
            },
            dismissButton = { TextButton(onClick = { confirmReset = false }) { Text("取消") } },
        )
    }

    // ST-2：禁用 Token 前确认
    if (confirmDisable) {
        AlertDialog(
            onDismissRequest = { confirmDisable = false },
            title = { Text("禁用开放 API Token") },
            text = { Text("禁用后所有外部脚本 / 客户端将立即失去面板 API 访问权限，直至重新生成 Token。确认继续？") },
            confirmButton = {
                TextButton(onClick = {
                    confirmDisable = false
                    scope.launch {
                        tokenBusy = true
                        var ok = false
                        apiGuard(onError = { toast(it.message, true) }) { Api.mcpTokenDisable(client); ok = true }
                        if (ok) {
                            tokenEnabled = false; tokenValue = ""; tokenShown = false
                            toast("已禁用")
                        }
                        tokenBusy = false
                    }
                }) { Text("确认禁用", color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { confirmDisable = false }) { Text("取消") } },
        )
    }
}
