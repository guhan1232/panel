// DashboardScreen.kt —— 仪表盘（银行首页式）：深蓝渐变英雄卡 + 浮起的指标白卡区，
// 3s 轮询 /api/dashboard/summary（与 Web 端节奏一致）。
package cn.hanyuxin.panel.ui

import androidx.compose.foundation.background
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
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Memory
import androidx.compose.material.icons.outlined.NetworkCheck
import androidx.compose.material.icons.outlined.Storage
import androidx.compose.material.icons.outlined.Speed
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalLifecycleOwner
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import cn.hanyuxin.panel.data.Api
import cn.hanyuxin.panel.data.DashboardSummary
import cn.hanyuxin.panel.data.ServerInfo
import cn.hanyuxin.panel.data.clientFor
import kotlinx.coroutines.delay

@Composable
fun DashboardScreen(server: ServerInfo) {
    var data by remember(server.host) { mutableStateOf<DashboardSummary?>(null) }
    var err by remember { mutableStateOf<String?>(null) }
    var paused by remember { mutableStateOf(false) } // 后台轮询门控
    var retry by remember { mutableStateOf(0) } // 首屏失败手动重试计数

    // 生命周期门控：ON_STOP 置暂停、ON_START 恢复（App 切后台/锁屏不再每 3s 请求）
    val lifecycleOwner = LocalLifecycleOwner.current
    DisposableEffect(lifecycleOwner) {
        val obs = LifecycleEventObserver { _, event ->
            when (event) {
                Lifecycle.Event.ON_START -> paused = false
                Lifecycle.Event.ON_STOP -> paused = true
                else -> {}
            }
        }
        lifecycleOwner.lifecycle.addObserver(obs)
        onDispose { lifecycleOwner.lifecycle.removeObserver(obs) }
    }

    LaunchedEffect(server.host, retry) {
        while (true) {
            if (paused) { delay(1000); continue } // 已切后台：不发请求，低频等待回前台
            apiGuard(onError = { err = (it::class.simpleName ?: "Error") + ": " + (it.message ?: "无详情") }) { Api.dashboard(clientFor(server)) }?.let { data = it; err = null }
            delay(3000)
        }
    }

    val d = data
    Column(Modifier.fillMaxSize()) {
        ErrorBanner(err?.let { if (d != null) it else null }) // 有数据时错误条覆盖在卡片下也可见
        if (d == null) {
            Column(Modifier.padding(16.dp)) {
                Text(if (err == null) "加载中…" else "加载失败", style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.Bold)
                Spacer(Modifier.height(12.dp))
                if (err == null) {
                    LoadingView()
                } else {
                    // 首屏失败：错误提示 + 重试按钮，不再恒显加载态
                    ErrorBanner(err)
                    Spacer(Modifier.height(12.dp))
                    Button(onClick = { retry++ }) { Text("重试") }
                }
            }
            return
        }
        LazyColumn(Modifier.fillMaxSize(), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            // ---- 英雄卡：深蓝渐变 + 主机名/系统徽标（银行风首页头卡）----
            item {
                val cur = d.current
                Column(Modifier.padding(horizontal = 16.dp)) {
                    Box(
                        Modifier
                            .fillMaxWidth()
                            .background(PanelBrandBrush, RoundedCornerShape(20.dp))
                            .padding(18.dp),
                    ) {
                        Column {
                            Row(verticalAlignment = Alignment.CenterVertically) {
                                Box(
                                    Modifier.size(42.dp).background(Color.White.copy(alpha = 0.18f), RoundedCornerShape(13.dp)),
                                    contentAlignment = Alignment.Center,
                                ) {
                                    Icon(Icons.Outlined.Dns, null, tint = Color.White, modifier = Modifier.size(22.dp))
                                }
                                Spacer(Modifier.width(12.dp))
                                Column {
                                    Text(
                                        d.host?.hostname ?: server.name.ifBlank { server.host },
                                        color = Color.White, fontWeight = FontWeight.Bold, fontSize = 17.sp,
                                    )
                                    Text(
                                        listOfNotNull(d.host?.platform, d.host?.platform_version, d.host?.kernel_arch).joinToString(" · "),
                                        color = Color.White.copy(alpha = 0.82f),
                                        fontSize = 11.sp,
                                    )
                                }
                            }
                            Spacer(Modifier.height(14.dp))
                            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                HeroChip("CPU ${pct(cur?.cpu ?: 0.0)}")
                                HeroChip("内存 ${pct(cur?.mem_pct ?: 0.0)}")
                                HeroChip("负载 ${String.format("%.2f", cur?.load1 ?: 0.0)}")
                            }
                        }
                    }
                }
            }
            // ---- 指标区：CPU / 内存 ----
            item {
                Row(
                    Modifier.padding(horizontal = 16.dp),
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    StatCard(
                        Icons.Outlined.Speed, "CPU", pct(d.current?.cpu ?: 0.0),
                        sub = "负载 ${String.format("%.2f", d.current?.load1 ?: 0.0)}",
                        tint = BrandBlue, modifier = Modifier.weight(1f),
                    )
                    StatCard(
                        Icons.Outlined.Memory, "内存", pct(d.current?.mem_pct ?: 0.0),
                        sub = "${humanSize(d.current?.mem_used ?: 0)} / ${humanSize(d.current?.mem_total ?: 0)}",
                        tint = InfoSky, modifier = Modifier.weight(1f),
                    )
                }
            }
            // ---- 指标区：下载 / 上传 ----
            item {
                Row(
                    Modifier.padding(horizontal = 16.dp),
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    StatCard(
                        Icons.Outlined.NetworkCheck, "下载", humanRate(d.current?.recv ?: 0),
                        sub = "实时接收", tint = ChartBlue, modifier = Modifier.weight(1f),
                    )
                    StatCard(
                        Icons.Outlined.NetworkCheck, "上传", humanRate(d.current?.sent ?: 0),
                        sub = "实时发送", tint = ChartOrange, modifier = Modifier.weight(1f),
                    )
                }
            }
            // ---- 趋势图 ----
            item {
                PanelCard {
                    SectionLabel("CPU 使用率")
                    LineChart(d.history.map { it.cpu }, BrandBlue)
                }
            }
            item {
                PanelCard {
                    SectionLabel("内存使用率")
                    LineChart(d.history.map { it.mem_pct }, InfoSky)
                }
            }
            item {
                PanelCard {
                    SectionLabel("网络速率")
                    Text("蓝色=下载 · 橙色=上传", fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    Spacer(Modifier.height(4.dp))
                    NetChart(d.history.map { it.recv.toDouble() }, d.history.map { it.sent.toDouble() })
                }
            }
            // ---- 磁盘 ----
            items(d.disks.size, key = { d.disks[it].mount }) { i ->
                val dk = d.disks[i]
                val dkTint = when {
                    dk.used_pct >= 90 -> DangerRed
                    dk.used_pct >= 80 -> WarnAmber
                    else -> OkGreen
                }
                Column(Modifier.padding(horizontal = 16.dp)) {
                    StatCard(
                        Icons.Outlined.Storage, dk.mount, pct(dk.used_pct),
                        sub = "${humanSize(dk.used)} / ${humanSize(dk.total)} · ${dk.fs}",
                        tint = dkTint,
                    )
                }
            }
            // ---- 主机信息 ----
            item {
                Column(Modifier.padding(horizontal = 16.dp)) {
                    d.host?.let {
                        PanelCard {
                            SectionLabel("主机信息")
                            Spacer(Modifier.height(6.dp))
                            KeyValue("主机名", it.hostname, mono = true)
                            KeyValue("系统", listOfNotNull(it.os, it.platform, it.platform_family).joinToString(" "))
                            KeyValue("内核", "${it.kernel_version} ${it.kernel_arch}", mono = true)
                            if (it.uptime > 0) KeyValue("运行时长", humanUptime(it.uptime))
                        }
                    }
                    Spacer(Modifier.height(8.dp))
                }
            }
        }
    }
}

private fun humanUptime(seconds: Long): String {
    val days = seconds / 86400
    val hours = (seconds % 86400) / 3600
    val minutes = (seconds % 3600) / 60
    return when {
        days > 0 -> "$days 天 $hours 小时"
        hours > 0 -> "$hours 小时 $minutes 分钟"
        else -> "$minutes 分钟"
    }
}
