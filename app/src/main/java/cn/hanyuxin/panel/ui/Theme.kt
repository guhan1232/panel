// Theme.kt —— 华夏银行鎏金风设计体系：白卡 + 金色主色 #B8934A + 强调橙 #F2590A；
// 深色跟随系统（深色保留暗金基调）。
package cn.hanyuxin.panel.ui

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color

private val LightScheme = lightColorScheme(
    primary = Color(0xFFB8934A),
    onPrimary = Color(0xFFFFFFFF),
    primaryContainer = Color(0xFFF5EBD7),
    onPrimaryContainer = Color(0xFF5C451A),
    secondary = Color(0xFF8A7A5C), // 中性暖灰（金融规范：无第二品牌色，secondary 只做中性辅助）
    onSecondary = Color(0xFFFFFFFF),
    secondaryContainer = Color(0xFFF0EEE8),
    onSecondaryContainer = Color(0xFF4E4638),
    tertiary = Color(0xFF0369A1),
    tertiaryContainer = Color(0xFFDBEAFE),
    background = Color(0xFFF6F5F2), // 画布（金融规范：表面对比即层级）
    onBackground = Color(0xFF26221A), // 墨色
    surface = Color(0xFFFFFFFF),
    onSurface = Color(0xFF26221A),
    surfaceVariant = Color(0xFFF0EEE8),
    onSurfaceVariant = Color(0xFF857E70),
    error = Color(0xFFD03238),
    onError = Color(0xFFFFFFFF),
    errorContainer = Color(0xFFFBE9E7),
    onErrorContainer = Color(0xFF7F1D1D),
    outline = Color(0xFFE7E3D8),
)

private val DarkScheme = darkColorScheme(
    primary = Color(0xFFD9BC6E),
    onPrimary = Color(0xFF2A2005),
    primaryContainer = Color(0xFF3E3116),
    onPrimaryContainer = Color(0xFFF5EBD7),
    secondary = Color(0xFFFF8A4C),
    onSecondary = Color(0xFF2A1205),
    background = Color(0xFF171410),
    onBackground = Color(0xFFE8E4DC),
    surface = Color(0xFF201C15),
    onSurface = Color(0xFFE8E4DC),
    surfaceVariant = Color(0xFF2B261D),
    onSurfaceVariant = Color(0xFFA89F8D),
    error = Color(0xFFF87171),
    onError = Color(0xFF2B0B0B),
    outline = Color(0xFF3E3729),
)

/** 模块彩色板（浅底可读的深色系，鎏金风语义色；深色主题下同样可读）。 */
object AppColors {
    val Teal = Color(0xFFB8934A) // 主金（保留旧引用名，色值已换银行金）
    val Blue = Color(0xFF2563EB)
    val Sky = Color(0xFF0369A1)
    val Violet = Color(0xFF7C3AED)
    val Amber = Color(0xFFB45309)
    val Emerald = Color(0xFF1F9D55)
    val Rose = Color(0xFFDC2626)
    val Indigo = Color(0xFF4F46E5)
    val Slate = Color(0xFF6B7280)
    val Green = Color(0xFF16A34A)
    val Gold = Color(0xFFC0953E)
    val AccentOrange = Color(0xFFF2590A)
}

/** 金融规范语义色（Wise 式单一品牌色 + 独立语义色板；浅底/深底均可读）。 */
val BrandBlue = Color(0xFFB8934A) // 历史引用名保留，色值=主金（唯一品牌色）
val BrandBlueDeep = Color(0xFF96742F) // 渐变深端
val BrandGold = Color(0xFFB8934A)
val OkGreen = Color(0xFF2E7D32) // 语义成功（独立于品牌色，不挪用）
val WarnAmber = Color(0xFFB45309)
val InfoSky = Color(0xFF0369A1)
val DangerRed = Color(0xFFD03238)
val IdleGray = Color(0xFF868685)
val ChartBlue = Color(0xFF0369A1)
val ChartOrange = Color(0xFFB45309) // 警示系（不再做第二品牌强调色）
val AccentOrange = Color(0xFFB8934A) // 兼容旧引用=主金

@Composable
fun AppTheme(content: @Composable () -> Unit) {
    MaterialTheme(colorScheme = if (isSystemInDarkTheme()) DarkScheme else LightScheme, content = content)
}
