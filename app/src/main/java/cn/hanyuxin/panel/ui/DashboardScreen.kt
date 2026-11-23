// DashboardScreen.kt —— 概览（华夏银行鎏金风布局）：
// 金色渐变头卡（主机名/运行徽章/IP/上下行网速 + 白色半透明 2×2 四象限宫格内嵌）
// + 白底分组条「运行趋势」（segmented 切换，双序列同坐标图）
// + 系统信息键值卡。
package cn.hanyuxin.panel.ui

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.ArrowDownward
import androidx.compose.material.icons.outlined.ArrowUpward
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.outlined.Memory
import androidx.compose.material.icons.outlined.Speed
import androidx.compose.material.icons.outlined.Storage
import androidx.compose.material.icons.outlined.ShowChart
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import cn.hanyuxin.panel.data.Api
import cn.hanyuxin.panel.data.DashboardSummary
import cn.hanyuxin.panel.data.ServerInfo
import cn.hanyuxin.panel.data.ServerStore
import cn.hanyuxin.panel.data.clientFor
import kotlinx.coroutines.delay

// 鎏金风头卡渐变（华夏金）：深金 → 亮金
internal val HeroBrush = Brush.verticalGradient(listOf(Color(0xFFB8863B), Color(0xFFE0BE6E)))
private val TrackGray = Color(0xFFF0EEE8)
private val Hairline = Color(0xFFEFEBE2)
private val LabelGray = Color(0xFF857E70)

/** 使用率色阶：低=绿 / 中=琥珀 / 高=红（头卡白字区只做进度条，白底区数字用强调橙）。 */
private fun tierColor(p: Float): Color = when {
    p < 0.5f -> OkGreen
    p < 0.8f -> WarnAmber
    else -> DangerRed
}

/** 头卡内白色半透明象限格：图标 + 白字标签 + 大号白字数值 + 细白进度条。 */
@Composable
private fun HeroCell(
    icon: ImageVector,
    title: String,
    progress: Float,
    bigText: String,
    subText: String,
    modifier: Modifier = Modifier,
) {
    Column(
        modifier.padding(horizontal = 12.dp, vertical = 12.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Icon(icon, contentDescription = title, tint = Color.White, modifier = Modifier.size(22.dp))
        Spacer(Modifier.height(6.dp))
        Text(title, fontSize = 11.sp, color = Color.White.copy(alpha = 0.9f))
        Spacer(Modifier.height(4.dp))
        Text(bigText, fontSize = 20.sp, fontWeight = FontWeight.Bold, color = Color.White)
        Spacer(Modifier.height(6.dp))
        // 细白进度条（低值保底 4% 可见）
        Box(
            Modifier
                .fillMaxWidth()
                .height(4.dp)
                .clip(RoundedCornerShape(2.dp))
                .background(Color.White.copy(alpha = 0.30f)),
        ) {
            Box(
                Modifier
                    .fillMaxWidth(maxOf(0.04f, progress.coerceIn(0f, 1f)))
                    .height(4.dp)
                    .background(Color.White),
            )
        }
        Spacer(Modifier.height(4.dp))
        Text(subText, fontSize = 9.sp, color = Color.White.copy(alpha = 0.75f), maxLines = 1)
    }
}

/** 白底区块分组条（华夏「账户服务/投资理财」式）：浅灰底条 + 加粗标题 + 右侧可选组件。 */
@Composable
private fun SectionBar(title: String, trailing: (@Composable () -> Unit)? = null) {
    Row(
        Modifier
            .fillMaxWidth()
            .background(MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.6f))
            .padding(horizontal = 14.dp, vertical = 7.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(title, fontSize = 13.sp, fontWeight = FontWeight.Bold)
        Spacer(Modifier.weight(1f))
        trailing?.invoke()
    }
}

/** 浅底状态 pill（实时/流畅等）。 */
@Composable
private fun StatePill(text: String, tint: Color) {
    Text(
        text,
        fontSize = 11.sp, fontWeight = FontWeight.Bold,
        color = tint,
        modifier = Modifier
            .background(tint.copy(alpha = 0.10f), RoundedCornerShape(5.dp))
            .padding(horizontal = 6.dp, vertical = 2.dp),
    )
}

/** 图例：色点 + 文字。 */
@Composable
private fun Legend(label: String, color: Color) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        Box(Modifier.size(8.dp).background(color, CircleShape))
        Spacer(Modifier.width(4.dp))
        Text(label, fontSize = 10.sp, color = LabelGray)
    }
}

/** 双序列趋势图：同一坐标系两条圆头折线 + 淡填充，先画 v2（下层）再画 v1。 */
@Composable
private fun TrendChart(
    v1: List<Double>, c1: Color,
    v2: List<Double>, c2: Color,
    yMax: Double,
    modifier: Modifier = Modifier,
) {
    Canvas(modifier.fillMaxWidth().height(150.dp)) {
        if (v1.size < 2 || yMax <= 0.0) return@Canvas
        fun series(values: List<Double>, color: Color) {
            if (values.size < 2) return
            val stepX = size.width / (values.size - 1)
            val path = Path()
            values.forEachIndexed { i, v ->
                val y = size.height - (v.coerceIn(0.0, yMax) / yMax * size.height).toFloat()
                if (i == 0) path.moveTo(0f, y) else path.lineTo(i * stepX, y)
            }
            drawPath(path, color, style = Stroke(width = 4f, cap = StrokeCap.Round, join = StrokeJoin.Round))
            val fill = Path().apply {
                addPath(path)
                lineTo(size.width, size.height)
                lineTo(0f, size.height)
                close()
            }
            drawPath(fill, color.copy(alpha = 0.10f))
        }
        series(v2, c2)
        series(v1, c1)
    }
}

@Composable
fun DashboardScreen(server: ServerInfo) {
    var data by remember(server.host) { mutableStateOf<DashboardSummary?>(null) }
    var err by remember { mutableStateOf<String?>(null) }

    LaunchedEffect(server.host) {
        while (true) {
            runCatching { Api.dashboard(clientFor(server)) }
                .onSuccess { data = it; err = null }
                .onFailure { err = (it::class.simpleName ?: "Error") + ": " + (it.message ?: "无详情") }
            delay(3000)
        }
    }

    val d = data
    val cur = d?.current
    val loadPct = ((cur?.load1 ?: 0.0) / 4.0).coerceIn(0.0, 1.0).toFloat() // 负载 / 4 核归一
    val disk = d?.disks?.firstOrNull()
    val uptimeDays = (d?.host?.uptime ?: 0) / 86400

    Column(Modifier.fillMaxSize().background(MaterialTheme.colorScheme.background)) {
        LazyColumn(
            Modifier.fillMaxSize(),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            if (d == null) {
                item {
                    Column(Modifier.padding(16.dp)) {
                        Text("概览", style = MaterialTheme.typography.headlineSmall, fontWeight = FontWeight.Bold)
                        Spacer(Modifier.height(10.dp))
                        LoadingView()
                        ErrorBanner(err)
                    }
                }
                return@LazyColumn
            }

            // ---- 金色渐变英雄头卡（通栏 + 波浪底边，华夏标志样式）：主机信息 + 上下行网速 + 内嵌 2×2 四象限宫格 ----
            item {
                Box(Modifier.fillMaxWidth()) {
                    Column(Modifier.background(HeroBrush).padding(start = 16.dp, end = 16.dp, top = 14.dp)) {
                            // 头行：主机名 + 运行徽章 / 右侧上下行网速
                            Row(verticalAlignment = Alignment.CenterVertically) {
                                Box(
                                    Modifier
                                        .size(40.dp)
                                        .background(Color.White.copy(alpha = 0.20f), RoundedCornerShape(11.dp)),
                                    contentAlignment = Alignment.Center,
                                ) {
                                    Icon(Icons.Outlined.Dns, null, tint = Color.White, modifier = Modifier.size(22.dp))
                                }
                                Spacer(Modifier.width(11.dp))
                                Column(Modifier.weight(1f)) {
                                    Row(verticalAlignment = Alignment.CenterVertically) {
                                        Text(
                                            d.host?.hostname ?: server.name.ifBlank { "服务器" },
                                            color = Color.White, fontSize = 16.sp, fontWeight = FontWeight.Bold,
                                        )
                                        Spacer(Modifier.width(6.dp))
                                        if (uptimeDays > 0) {
                                            Text(
                                                "运行 $uptimeDays 天",
                                                color = Color.White, fontSize = 10.sp, fontWeight = FontWeight.Bold,
                                                modifier = Modifier
                                                    .background(Color.White.copy(alpha = 0.22f), RoundedCornerShape(5.dp))
                                                    .padding(horizontal = 6.dp, vertical = 2.dp),
                                            )
                                        }
                                    }
                                    Text(
                                        server.host.removePrefix("https://").removePrefix("http://"),
                                        color = Color.White.copy(alpha = 0.78f), fontSize = 11.sp,
                                    )
                                }
                                Column(horizontalAlignment = Alignment.End) {
                                    Row(verticalAlignment = Alignment.CenterVertically) {
                                        Icon(Icons.Outlined.ArrowDownward, null, tint = Color.White, modifier = Modifier.size(12.dp))
                                        Text(" " + humanRate(cur?.recv ?: 0), color = Color.White, fontSize = 11.sp, fontWeight = FontWeight.Bold)
                                    }
                                    Spacer(Modifier.height(3.dp))
                                    Row(verticalAlignment = Alignment.CenterVertically) {
                                        Icon(Icons.Outlined.ArrowUpward, null, tint = Color.White, modifier = Modifier.size(12.dp))
                                        Text(" " + humanRate(cur?.sent ?: 0), color = Color.White, fontSize = 11.sp, fontWeight = FontWeight.Bold)
                                    }
                                }
                            }
                            Spacer(Modifier.height(14.dp))
                            // 内嵌 2×2 四象限宫格（白色细分隔线，华夏头卡宫格式）
                            Box(
                                Modifier
                                    .fillMaxWidth()
                                    .clip(RoundedCornerShape(13.dp))
                                    .background(Color.White.copy(alpha = 0.12f)),
                            ) {
                                Column {
                                    Row(Modifier.height(IntrinsicSize.Min)) {
                                        HeroCell(
                                            icon = Icons.Outlined.Speed,
                                            title = "CPU",
                                            progress = ((cur?.cpu ?: 0.0) / 100.0).toFloat(),
                                            bigText = pct(cur?.cpu ?: 0.0),
                                            subText = "负载 ${String.format("%.2f", cur?.load1 ?: 0.0)} · 4 核",
                                            modifier = Modifier.weight(1f),
                                        )
                                        Box(Modifier.width(1.dp).fillMaxHeight().background(Color.White.copy(alpha = 0.25f)))
                                        HeroCell(
                                            icon = Icons.Outlined.Memory,
                                            title = "内存",
                                            progress = ((cur?.mem_pct ?: 0.0) / 100.0).toFloat(),
                                            bigText = pct(cur?.mem_pct ?: 0.0),
                                            subText = "${humanSize(cur?.mem_used ?: 0)} / ${humanSize(cur?.mem_total ?: 0)}",
                                            modifier = Modifier.weight(1f),
                                        )
                                    }
                                    Box(Modifier.fillMaxWidth().height(1.dp).background(Color.White.copy(alpha = 0.25f)))
                                    Row(Modifier.height(IntrinsicSize.Min)) {
                                        HeroCell(
                                            icon = Icons.Outlined.ShowChart,
                                            title = "负载",
                                            progress = loadPct,
                                            bigText = String.format("%.2f", cur?.load1 ?: 0.0),
                                            subText = if (loadPct < 0.5f) "流畅 · 4 核" else if (loadPct < 0.8f) "正常 · 4 核" else "繁忙 · 4 核",
                                            modifier = Modifier.weight(1f),
                                        )
                                        Box(Modifier.width(1.dp).fillMaxHeight().background(Color.White.copy(alpha = 0.25f)))
                                        HeroCell(
                                            icon = Icons.Outlined.Storage,
                                            title = "磁盘 ${disk?.mount ?: "/"}",
                                            progress = ((disk?.used_pct ?: 0.0) / 100.0).toFloat(),
                                            bigText = pct(disk?.used_pct ?: 0.0),
                                            subText = "${humanSize(disk?.used ?: 0)} / ${humanSize(disk?.total ?: 0)}",
                                            modifier = Modifier.weight(1f),
                                        )
                                    }
                                }
                            }
                            Spacer(Modifier.height(18.dp)) // 波浪区留白（波浪 Canvas 叠在金色区底部）
                        }
                        // 波浪底边（华夏头卡标志）：绘制背景色波浪覆盖金色区下缘
                        val bg = MaterialTheme.colorScheme.background
                        Canvas(
                            Modifier
                                .fillMaxWidth()
                                .height(26.dp)
                                .align(Alignment.BottomCenter),
                        ) {
                            val w = size.width
                            val h = size.height
                            val wave = Path().apply {
                                moveTo(0f, h * 0.50f)
                                cubicTo(w * 0.22f, h * 1.25f, w * 0.42f, -h * 0.25f, w * 0.68f, h * 0.30f)
                                cubicTo(w * 0.85f, h * 0.60f, w * 0.93f, h * 0.50f, w, h * 0.42f)
                                lineTo(w, h)
                                lineTo(0f, h)
                                close()
                            }
                            drawPath(wave, bg)
                        }
                    }
                }

            // ---- 运行趋势：分组条 + 单卡 segmented 切换（CPU/内存/网速）----
            item {
                SectionBar("运行趋势") { StatePill("实时", BrandGold) }
            }
            item {
                Column(Modifier.padding(horizontal = 14.dp)) {
                    PanelCard {
                        val mode = remember { mutableStateOf(0) }
                        Segmented(listOf("CPU", "内存", "网速"), mode.value, onSelect = { mode.value = it })
                        Spacer(Modifier.height(10.dp))
                        when (mode.value) {
                            1 -> {
                                val memMax = maxOf(10.0, (d.history.maxOfOrNull { it.mem_pct } ?: 0.0) * 1.15)
                                Row(verticalAlignment = Alignment.CenterVertically) {
                                    Text("内存使用率（量程 ${memMax.toInt()}%）", fontSize = 11.sp, color = LabelGray)
                                    Spacer(Modifier.weight(1f))
                                    Legend("内存", InfoSky)
                                }
                                Spacer(Modifier.height(4.dp))
                                TrendChart(
                                    d.history.map { it.mem_pct }, InfoSky,
                                    emptyList(), Color.Transparent, memMax,
                                )
                            }
                            2 -> {
                                val peak = maxOf(
                                    d.history.maxOfOrNull { it.recv.toDouble() } ?: 1.0,
                                    d.history.maxOfOrNull { it.sent.toDouble() } ?: 1.0,
                                    1.0,
                                ) * 1.1
                                Row(verticalAlignment = Alignment.CenterVertically) {
                                    Text("网络速率", fontSize = 11.sp, color = LabelGray)
                                    Spacer(Modifier.weight(1f))
                                    Legend("下载", ChartBlue)
                                    Spacer(Modifier.width(10.dp))
                                    Legend("上传", ChartOrange)
                                }
                                Spacer(Modifier.height(4.dp))
                                TrendChart(
                                    d.history.map { it.recv.toDouble() }, ChartBlue,
                                    d.history.map { it.sent.toDouble() }, ChartOrange,
                                    peak,
                                )
                            }
                            else -> {
                                val cpuMax = maxOf(5.0, (d.history.maxOfOrNull { it.cpu } ?: 0.0) * 1.15)
                                Row(verticalAlignment = Alignment.CenterVertically) {
                                    Text("CPU 使用率（量程 ${cpuMax.toInt()}%）", fontSize = 11.sp, color = LabelGray)
                                    Spacer(Modifier.weight(1f))
                                    Legend("CPU", BrandGold)
                                }
                                Spacer(Modifier.height(4.dp))
                                TrendChart(
                                    d.history.map { it.cpu }, BrandGold,
                                    emptyList(), Color.Transparent, cpuMax,
                                )
                            }
                        }
                    }
                }
            }

            // ---- 系统信息：分组条 + 键值卡 ----
            item { SectionBar("系统信息") }
            item {
                Column(Modifier.padding(horizontal = 14.dp)) {
                    PanelCard {
                        d.host?.let {
                            KeyValue("主机名", it.hostname, mono = true)
                            KeyValue("系统", listOfNotNull(it.os, it.platform, it.platform_family).joinToString(" "))
                            val kernel = "${it.kernel_version} ${it.kernel_arch}".trim()
                            if (kernel.isNotEmpty()) KeyValue("内核", kernel, mono = true)
                            if (it.uptime > 0) KeyValue("运行时长", humanUptime(it.uptime))
                        }
                    }
                    Spacer(Modifier.height(6.dp))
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
