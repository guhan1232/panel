// Theme.kt —— 银行 APP 风格浅色主题：浅灰底 + 白卡片 + 深蓝主色（服务器管理场景的稳重基调）。
package cn.hanyuxin.panel.ui

import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color

// ---- 语义色板（银行风：克制、可读、低饱和点缀）----
// 主色：稳重深蓝；辅助：鎏金橙（强调）；成功：绿；警示：琥珀；信息：天蓝。
val BrandBlue = Color(0xFF1E4FA3) // 主蓝（按钮/选中/链接）
val BrandBlueDeep = Color(0xFF16407F) // 深蓝（渐变深端）
val BrandGold = Color(0xFFC8A24B) // 金色（银行风点缀，用于强调徽标）
val OkGreen = Color(0xFF1F9D55) // 成功/运行中
val WarnAmber = Color(0xFFB45309) // 警告/ degraded
val InfoSky = Color(0xFF0369A1) // 信息/下载
val DangerRed = Color(0xFFDC2626) // 危险操作（error 兜底同色）
val IdleGray = Color(0xFF6B7280) // 中性/未启用
val ChartBlue = Color(0xFF2563EB) // 图表-下载
val ChartOrange = Color(0xFFD97706) // 图表-上传

private val LightScheme = lightColorScheme(
    primary = BrandBlue,
    onPrimary = Color.White,
    primaryContainer = Color(0xFFDCE7F7),
    onPrimaryContainer = Color(0xFF12315F),
    secondary = BrandGold,
    onSecondary = Color.White,
    secondaryContainer = Color(0xFFF4EBD3),
    onSecondaryContainer = Color(0xFF5C4A17),
    tertiary = InfoSky,
    tertiaryContainer = Color(0xFFDBEAFE),
    background = Color(0xFFF3F5F9),
    onBackground = Color(0xFF1A2233),
    surface = Color.White,
    onSurface = Color(0xFF1A2233),
    surfaceVariant = Color(0xFFEDF0F6),
    onSurfaceVariant = Color(0xFF64748B),
    error = DangerRed,
    onError = Color.White,
    errorContainer = Color(0xFFFDE8E8),
    onErrorContainer = Color(0xFF7F1D1D),
    outline = Color(0xFFD5DCE8),
    outlineVariant = Color(0xFFE2E7F0),
)

@Composable
fun AppTheme(content: @Composable () -> Unit) {
    MaterialTheme(colorScheme = LightScheme, content = content)
}
