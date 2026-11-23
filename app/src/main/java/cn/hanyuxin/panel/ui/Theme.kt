// Theme.kt —— 银行 APP 风格设计体系：浅蓝灰底 #F3F5F9 + 白卡 + 深蓝主色 #1E4FA3；
// 深色跟随系统（深色保留服务器管理场景的藏蓝基调）。
package cn.hanyuxin.panel.ui

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color

private val LightScheme = lightColorScheme(
    primary = Color(0xFF1E4FA3),
    onPrimary = Color(0xFFFFFFFF),
    primaryContainer = Color(0xFFDCE7F7),
    onPrimaryContainer = Color(0xFF12315F),
    secondary = Color(0xFFC8A24B),
    onSecondary = Color(0xFFFFFFFF),
    secondaryContainer = Color(0xFFF4EBD3),
    onSecondaryContainer = Color(0xFF5C4A17),
    tertiary = Color(0xFF0369A1),
    tertiaryContainer = Color(0xFFDBEAFE),
    background = Color(0xFFF3F5F9),
    onBackground = Color(0xFF1A2233),
    surface = Color(0xFFFFFFFF),
    onSurface = Color(0xFF1A2233),
    surfaceVariant = Color(0xFFEDF0F6),
    onSurfaceVariant = Color(0xFF64748B),
    error = Color(0xFFDC2626),
    onError = Color(0xFFFFFFFF),
    errorContainer = Color(0xFFFDE8E8),
    onErrorContainer = Color(0xFF7F1D1D),
    outline = Color(0xFFD5DCE8),
)

private val DarkScheme = darkColorScheme(
    primary = Color(0xFF7FA8E8),
    onPrimary = Color(0xFF0B1F42),
    primaryContainer = Color(0xFF1E3A6E),
    onPrimaryContainer = Color(0xFFCFE0FA),
    secondary = Color(0xFFD9BC6E),
    onSecondary = Color(0xFF2A2005),
    background = Color(0xFF0E1526),
    onBackground = Color(0xFFE2E8F0),
    surface = Color(0xFF16203A),
    onSurface = Color(0xFFE2E8F0),
    surfaceVariant = Color(0xFF1E2A47),
    onSurfaceVariant = Color(0xFF94A3B8),
    error = Color(0xFFF87171),
    onError = Color(0xFF2B0B0B),
    outline = Color(0xFF2C3A55),
)

/** 模块彩色板（浅底可读的深色系，银行风语义色；深色主题下同样可读）。 */
object AppColors {
    val Teal = Color(0xFF1E4FA3) // 主蓝（保留旧引用名，色值已换银行蓝）
    val Blue = Color(0xFF2563EB)
    val Sky = Color(0xFF0369A1)
    val Violet = Color(0xFF7C3AED)
    val Amber = Color(0xFFB45309)
    val Emerald = Color(0xFF1F9D55)
    val Rose = Color(0xFFDC2626)
    val Indigo = Color(0xFF4F46E5)
    val Slate = Color(0xFF64748B)
    val Green = Color(0xFF16A34A)
    val Gold = Color(0xFFC8A24B)
}

/** 银行风语义色（全包共享；浅底/深底均可读的深色系）。 */
val BrandBlue = Color(0xFF1E4FA3)
val BrandBlueDeep = Color(0xFF16407F)
val BrandGold = Color(0xFFC8A24B)
val OkGreen = Color(0xFF1F9D55)
val WarnAmber = Color(0xFFB45309)
val InfoSky = Color(0xFF0369A1)
val DangerRed = Color(0xFFDC2626)
val IdleGray = Color(0xFF6B7280)
val ChartBlue = Color(0xFF2563EB)
val ChartOrange = Color(0xFFD97706)

@Composable
fun AppTheme(content: @Composable () -> Unit) {
    MaterialTheme(colorScheme = if (isSystemInDarkTheme()) DarkScheme else LightScheme, content = content)
}
