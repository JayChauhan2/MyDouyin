package dev.margbug.mydouyin.tv.ui.designsystem

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.PathBuilder
import androidx.compose.ui.graphics.vector.path
import androidx.compose.ui.unit.dp

/**
 * Clean 24dp Lucide-style stroke & fill vector icons shared across Phone UI (and reusable on TV).
 * Hand-inlined to keep sideloaded universal APK size compact without material-icons-extended.
 */
object PhoneIcons {
    private inline fun strokeIcon(
        name: String,
        strokeWidth: Float = 1.9f,
        block: PathBuilder.() -> Unit,
    ): ImageVector = ImageVector.Builder(
        name = name,
        defaultWidth = 24.dp,
        defaultHeight = 24.dp,
        viewportWidth = 24f,
        viewportHeight = 24f,
    ).path(
        fill = null,
        stroke = SolidColor(Color.Black),
        strokeLineWidth = strokeWidth,
        strokeLineCap = StrokeCap.Round,
        strokeLineJoin = StrokeJoin.Round,
        pathBuilder = block,
    ).build()

    private inline fun fillIcon(
        name: String,
        block: PathBuilder.() -> Unit,
    ): ImageVector = ImageVector.Builder(
        name = name,
        defaultWidth = 24.dp,
        defaultHeight = 24.dp,
        viewportWidth = 24f,
        viewportHeight = 24f,
    ).path(
        fill = SolidColor(Color.Black),
        pathBuilder = block,
    ).build()

    val Discover: ImageVector by lazy {
        strokeIcon("Discover") {
            // Compass circle
            moveTo(12f, 2.5f)
            arcTo(9.5f, 9.5f, 0f, true, true, 11.99f, 2.5f)
            close()
            // Diamond needle
            moveTo(16.24f, 7.76f)
            lineTo(14.12f, 14.12f)
            lineTo(7.76f, 16.24f)
            lineTo(9.88f, 9.88f)
            close()
        }
    }

    val Search: ImageVector by lazy {
        strokeIcon("Search") {
            moveTo(11f, 3.5f)
            arcTo(7.5f, 7.5f, 0f, true, true, 10.99f, 3.5f)
            close()
            moveTo(20.5f, 20.5f)
            lineTo(16.4f, 16.4f)
        }
    }

    /** A paper plane: 抖音私信 (#703). */
    val Message: ImageVector by lazy {
        strokeIcon("Message") {
            moveTo(21.5f, 2.5f)
            lineTo(10.5f, 13.5f)
            moveTo(21.5f, 2.5f)
            lineTo(14.5f, 21.5f)
            lineTo(10.5f, 13.5f)
            lineTo(2.5f, 9.5f)
            close()
        }
    }

    val Library: ImageVector by lazy {
        strokeIcon("Library") {
            moveTo(4f, 5f)
            verticalLineTo(19f)
            moveTo(9f, 5f)
            verticalLineTo(19f)
            moveTo(14f, 5f)
            lineTo(19.5f, 19f)
        }
    }

    val Settings: ImageVector by lazy {
        strokeIcon("Settings") {
            moveTo(12f, 9f)
            arcTo(3f, 3f, 0f, true, true, 11.99f, 9f)
            close()
            moveTo(19.4f, 15f)
            arcTo(1.65f, 1.65f, 0f, false, false, 19.73f, 16.82f)
            lineTo(19.79f, 16.88f)
            arcTo(2f, 2f, 0f, false, true, 16.96f, 19.71f)
            lineTo(16.9f, 19.65f)
            arcTo(1.65f, 1.65f, 0f, false, false, 15.08f, 19.32f)
            arcTo(1.65f, 1.65f, 0f, false, false, 14.08f, 20.83f)
            verticalLineTo(21f)
            arcTo(2f, 2f, 0f, false, true, 10.08f, 21f)
            verticalLineTo(20.91f)
            arcTo(1.65f, 1.65f, 0f, false, false, 9f, 19.4f)
            arcTo(1.65f, 1.65f, 0f, false, false, 7.18f, 19.73f)
            lineTo(7.12f, 19.79f)
            arcTo(2f, 2f, 0f, false, true, 4.29f, 16.96f)
            lineTo(4.35f, 16.9f)
            arcTo(1.65f, 1.65f, 0f, false, false, 4.68f, 15.08f)
            arcTo(1.65f, 1.65f, 0f, false, false, 3.17f, 14.08f)
            horizontalLineTo(3f)
            arcTo(2f, 2f, 0f, false, true, 3f, 10.08f)
            horizontalLineTo(3.09f)
            arcTo(1.65f, 1.65f, 0f, false, false, 4.6f, 9f)
            arcTo(1.65f, 1.65f, 0f, false, false, 4.27f, 7.18f)
            lineTo(4.21f, 7.12f)
            arcTo(2f, 2f, 0f, false, true, 7.04f, 4.29f)
            lineTo(7.1f, 4.35f)
            arcTo(1.65f, 1.65f, 0f, false, false, 8.92f, 4.68f)
            horizontalLineTo(9f)
            arcTo(1.65f, 1.65f, 0f, false, false, 10f, 3.17f)
            verticalLineTo(3f)
            arcTo(2f, 2f, 0f, false, true, 14f, 3f)
            verticalLineTo(3.09f)
            arcTo(1.65f, 1.65f, 0f, false, false, 15f, 4.6f)
            arcTo(1.65f, 1.65f, 0f, false, false, 16.82f, 4.27f)
            lineTo(16.88f, 4.21f)
            arcTo(2f, 2f, 0f, false, true, 19.71f, 7.04f)
            lineTo(19.65f, 7.1f)
            arcTo(1.65f, 1.65f, 0f, false, false, 19.32f, 8.92f)
            verticalLineTo(9f)
            arcTo(1.65f, 1.65f, 0f, false, false, 20.83f, 10f)
            horizontalLineTo(21f)
            arcTo(2f, 2f, 0f, false, true, 21f, 14f)
            horizontalLineTo(20.91f)
            arcTo(1.65f, 1.65f, 0f, false, false, 19.4f, 15f)
            close()
        }
    }

    val ChevronDown: ImageVector by lazy {
        strokeIcon("ChevronDown", 2.1f) {
            moveTo(6f, 9f)
            lineTo(12f, 15f)
            lineTo(18f, 9f)
        }
    }

    val ChevronUp: ImageVector by lazy {
        strokeIcon("ChevronUp", 2.1f) {
            moveTo(6f, 15f)
            lineTo(12f, 9f)
            lineTo(18f, 15f)
        }
    }

    val ArrowUpTriangle: ImageVector by lazy {
        strokeIcon("ArrowUpTriangle", 1.9f) {
            moveTo(12f, 5.5f)
            lineTo(19f, 17.5f)
            horizontalLineTo(5f)
            close()
        }
    }

    val ArrowUpTriangleFilled: ImageVector by lazy {
        fillIcon("ArrowUpTriangleFilled") {
            moveTo(12f, 5f)
            lineTo(19.5f, 18f)
            horizontalLineTo(4.5f)
            close()
        }
    }

    val ArrowDownTriangle: ImageVector by lazy {
        strokeIcon("ArrowDownTriangle", 1.9f) {
            moveTo(12f, 18.5f)
            lineTo(19f, 6.5f)
            horizontalLineTo(5f)
            close()
        }
    }

    val ArrowDownTriangleFilled: ImageVector by lazy {
        fillIcon("ArrowDownTriangleFilled") {
            moveTo(12f, 19f)
            lineTo(19.5f, 6f)
            horizontalLineTo(4.5f)
            close()
        }
    }

    val ChevronRight: ImageVector by lazy {
        strokeIcon("ChevronRight", 2f) {
            moveTo(9f, 6f)
            lineTo(15f, 12f)
            lineTo(9f, 18f)
        }
    }

    val ArrowLeft: ImageVector by lazy {
        strokeIcon("ArrowLeft", 2f) {
            moveTo(19f, 12f)
            horizontalLineTo(5f)
            moveTo(12f, 19f)
            lineTo(5f, 12f)
            lineTo(12f, 5f)
        }
    }

    val ArrowUpRight: ImageVector by lazy {
        strokeIcon("ArrowUpRight", 1.9f) {
            moveTo(7f, 17f)
            lineTo(17f, 7f)
            moveTo(8f, 7f)
            horizontalLineTo(17f)
            verticalLineTo(16f)
        }
    }

    val Close: ImageVector by lazy {
        strokeIcon("Close", 2f) {
            moveTo(18f, 6f)
            lineTo(6f, 18f)
            moveTo(6f, 6f)
            lineTo(18f, 18f)
        }
    }

    val Play: ImageVector by lazy {
        fillIcon("Play") {
            moveTo(7.5f, 5.2f)
            curveTo(7.5f, 4.4f, 8.38f, 3.92f, 9.05f, 4.35f)
            lineTo(19.2f, 11.15f)
            curveTo(19.8f, 11.55f, 19.8f, 12.45f, 19.2f, 12.85f)
            lineTo(9.05f, 19.65f)
            curveTo(8.38f, 20.08f, 7.5f, 19.6f, 7.5f, 18.8f)
            close()
        }
    }

    val Pause: ImageVector by lazy {
        fillIcon("Pause") {
            moveTo(6.5f, 5f)
            horizontalLineTo(10f)
            verticalLineTo(19f)
            horizontalLineTo(6.5f)
            close()
            moveTo(14f, 5f)
            horizontalLineTo(17.5f)
            verticalLineTo(19f)
            horizontalLineTo(14f)
            close()
        }
    }

    val SkipBack: ImageVector by lazy {
        strokeIcon("SkipBack") {
            moveTo(19f, 20f)
            lineTo(9f, 12f)
            lineTo(19f, 4f)
            close()
            moveTo(5f, 19f)
            verticalLineTo(5f)
        }
    }

    val SkipForward: ImageVector by lazy {
        strokeIcon("SkipForward") {
            moveTo(5f, 4f)
            lineTo(15f, 12f)
            lineTo(5f, 20f)
            close()
            moveTo(19f, 5f)
            verticalLineTo(19f)
        }
    }

    val Refresh: ImageVector by lazy {
        strokeIcon("Refresh") {
            moveTo(21f, 12f)
            arcTo(9f, 9f, 0f, true, true, 18.36f, 5.64f)
            lineTo(21f, 8f)
            moveTo(21f, 3f)
            verticalLineTo(8f)
            horizontalLineTo(16f)
        }
    }

    val Heart: ImageVector by lazy {
        strokeIcon("Heart") {
            moveTo(12f, 20.3f)
            lineTo(10.55f, 19f)
            curveTo(5.4f, 14.36f, 2f, 11.28f, 2f, 7.5f)
            curveTo(2f, 4.42f, 4.42f, 2f, 7.5f, 2f)
            curveTo(9.24f, 2f, 10.91f, 2.81f, 12f, 4.09f)
            curveTo(13.09f, 2.81f, 14.76f, 2f, 16.5f, 2f)
            curveTo(19.58f, 2f, 22f, 4.42f, 22f, 7.5f)
            curveTo(22f, 11.28f, 18.6f, 14.36f, 13.45f, 19f)
            close()
        }
    }

    val HeartFilled: ImageVector by lazy {
        fillIcon("HeartFilled") {
            moveTo(12f, 20.8f)
            lineTo(10.55f, 19.48f)
            curveTo(5.4f, 14.81f, 2f, 11.73f, 2f, 7.95f)
            curveTo(2f, 4.87f, 4.42f, 2.45f, 7.5f, 2.45f)
            curveTo(9.24f, 2.45f, 10.91f, 3.26f, 12f, 4.54f)
            curveTo(13.09f, 3.26f, 14.76f, 2.45f, 16.5f, 2.45f)
            curveTo(19.58f, 2.45f, 22f, 4.87f, 22f, 7.95f)
            curveTo(22f, 11.73f, 18.6f, 14.81f, 13.45f, 19.48f)
            close()
        }
    }

    val Star: ImageVector by lazy {
        strokeIcon("Star") {
            moveTo(12f, 2.5f)
            lineTo(14.9f, 8.4f)
            lineTo(21.4f, 9.35f)
            lineTo(16.7f, 13.9f)
            lineTo(17.8f, 20.4f)
            lineTo(12f, 17.35f)
            lineTo(6.2f, 20.4f)
            lineTo(7.3f, 13.9f)
            lineTo(2.6f, 9.35f)
            lineTo(9.1f, 8.4f)
            close()
        }
    }

    val StarFilled: ImageVector by lazy {
        fillIcon("StarFilled") {
            moveTo(12f, 2.5f)
            lineTo(14.9f, 8.4f)
            lineTo(21.4f, 9.35f)
            lineTo(16.7f, 13.9f)
            lineTo(17.8f, 20.4f)
            lineTo(12f, 17.35f)
            lineTo(6.2f, 20.4f)
            lineTo(7.3f, 13.9f)
            lineTo(2.6f, 9.35f)
            lineTo(9.1f, 8.4f)
            close()
        }
    }

    val Comment: ImageVector by lazy {
        strokeIcon("Comment") {
            // The short arc runs under the bubble to the tail and the long one over the top: swapped,
            // the bubble swung below its box onto the rail's 评论 label like a headset (#898).
            moveTo(21f, 11.5f)
            arcTo(8.5f, 8.5f, 0f, false, true, 7.2f, 18.2f)
            lineTo(3f, 20f)
            lineTo(4.7f, 15.8f)
            arcTo(8.5f, 8.5f, 0f, true, true, 21f, 11.5f)
            close()
        }
    }

    val Share: ImageVector by lazy {
        strokeIcon("Share") {
            moveTo(4f, 12f)
            verticalLineTo(19f)
            arcTo(2f, 2f, 0f, false, false, 6f, 21f)
            horizontalLineTo(18f)
            arcTo(2f, 2f, 0f, false, false, 20f, 19f)
            verticalLineTo(12f)
            moveTo(16f, 6f)
            lineTo(12f, 2f)
            lineTo(8f, 6f)
            moveTo(12f, 2f)
            verticalLineTo(15f)
        }
    }

    val Headphones: ImageVector by lazy {
        strokeIcon("Headphones") {
            moveTo(3f, 18f)
            verticalLineTo(12f)
            arcTo(9f, 9f, 0f, false, true, 21f, 12f)
            verticalLineTo(18f)
            moveTo(21f, 19f)
            arcTo(2f, 2f, 0f, false, true, 19f, 21f)
            horizontalLineTo(18f)
            arcTo(2f, 2f, 0f, false, true, 16f, 19f)
            verticalLineTo(16f)
            arcTo(2f, 2f, 0f, false, true, 18f, 14f)
            horizontalLineTo(21f)
            close()
            moveTo(3f, 19f)
            arcTo(2f, 2f, 0f, false, false, 5f, 21f)
            horizontalLineTo(6f)
            arcTo(2f, 2f, 0f, false, false, 8f, 19f)
            verticalLineTo(16f)
            arcTo(2f, 2f, 0f, false, false, 6f, 14f)
            horizontalLineTo(3f)
            close()
        }
    }

    val ListIcon: ImageVector by lazy {
        strokeIcon("List") {
            moveTo(8f, 6f)
            horizontalLineTo(21f)
            moveTo(8f, 12f)
            horizontalLineTo(21f)
            moveTo(8f, 18f)
            horizontalLineTo(21f)
            moveTo(3f, 6f)
            horizontalLineTo(3.01f)
            moveTo(3f, 12f)
            horizontalLineTo(3.01f)
            moveTo(3f, 18f)
            horizontalLineTo(3.01f)
        }
    }

    val Grid: ImageVector by lazy {
        strokeIcon("Grid") {
            moveTo(3f, 3f)
            horizontalLineTo(10f)
            verticalLineTo(10f)
            horizontalLineTo(3f)
            close()
            moveTo(14f, 3f)
            horizontalLineTo(21f)
            verticalLineTo(10f)
            horizontalLineTo(14f)
            close()
            moveTo(14f, 14f)
            horizontalLineTo(21f)
            verticalLineTo(21f)
            horizontalLineTo(14f)
            close()
            moveTo(3f, 14f)
            horizontalLineTo(10f)
            verticalLineTo(21f)
            horizontalLineTo(3f)
            close()
        }
    }

    val Timer: ImageVector by lazy {
        strokeIcon("Timer") {
            moveTo(10f, 2f)
            horizontalLineTo(14f)
            moveTo(12f, 14f)
            lineTo(15f, 11f)
            moveTo(12f, 6f)
            arcTo(8f, 8f, 0f, true, true, 11.99f, 6f)
            close()
        }
    }

    val Lock: ImageVector by lazy {
        strokeIcon("Lock") {
            moveTo(5f, 11f)
            horizontalLineTo(19f)
            verticalLineTo(20f)
            arcTo(2f, 2f, 0f, false, true, 17f, 22f)
            horizontalLineTo(7f)
            arcTo(2f, 2f, 0f, false, true, 5f, 20f)
            close()
            moveTo(7f, 11f)
            verticalLineTo(7f)
            arcTo(5f, 5f, 0f, false, true, 17f, 7f)
            verticalLineTo(11f)
        }
    }

    val More: ImageVector by lazy {
        fillIcon("More") {
            moveTo(6f, 12f)
            arcTo(1.75f, 1.75f, 0f, true, true, 5.99f, 12f)
            close()
            moveTo(12f, 12f)
            arcTo(1.75f, 1.75f, 0f, true, true, 11.99f, 12f)
            close()
            moveTo(18f, 12f)
            arcTo(1.75f, 1.75f, 0f, true, true, 17.99f, 12f)
            close()
        }
    }

    val Plus: ImageVector by lazy {
        strokeIcon("Plus", 2f) {
            moveTo(12f, 5f)
            verticalLineTo(19f)
            moveTo(5f, 12f)
            horizontalLineTo(19f)
        }
    }

    val Check: ImageVector by lazy {
        strokeIcon("Check", 2.2f) {
            moveTo(20f, 6f)
            lineTo(9f, 17f)
            lineTo(4f, 12f)
        }
    }

    val ShieldCheck: ImageVector by lazy {
        strokeIcon("ShieldCheck") {
            moveTo(12f, 22f)
            reflectiveCurveTo(20f, 18f, 20f, 12f)
            verticalLineTo(5f)
            lineTo(12f, 2f)
            lineTo(4f, 5f)
            verticalLineTo(12f)
            curveTo(4f, 18f, 12f, 22f, 12f, 22f)
            close()
            moveTo(9f, 12f)
            lineTo(11f, 14f)
            lineTo(15f, 10f)
        }
    }

    val Wifi: ImageVector by lazy {
        strokeIcon("Wifi") {
            moveTo(5f, 12.55f)
            arcTo(11f, 11f, 0f, false, true, 19.08f, 12.55f)
            moveTo(1.42f, 9f)
            arcTo(16f, 16f, 0f, false, true, 22.58f, 9f)
            moveTo(8.53f, 16.11f)
            arcTo(6f, 6f, 0f, false, true, 15.48f, 16.11f)
            moveTo(12f, 20f)
            horizontalLineTo(12.01f)
        }
    }

    val Tv: ImageVector by lazy {
        strokeIcon("Tv") {
            moveTo(2f, 7f)
            horizontalLineTo(22f)
            verticalLineTo(20f)
            horizontalLineTo(2f)
            close()
            moveTo(17f, 2f)
            lineTo(12f, 7f)
            lineTo(7f, 2f)
        }
    }

    val BookOpen: ImageVector by lazy {
        strokeIcon("BookOpen") {
            moveTo(2f, 4f)
            horizontalLineTo(8f)
            arcTo(4f, 4f, 0f, false, true, 12f, 8f)
            verticalLineTo(20f)
            arcTo(3f, 3f, 0f, false, false, 9f, 17f)
            horizontalLineTo(2f)
            close()
            moveTo(22f, 4f)
            horizontalLineTo(16f)
            arcTo(4f, 4f, 0f, false, false, 12f, 8f)
            verticalLineTo(20f)
            arcTo(3f, 3f, 0f, false, true, 15f, 17f)
            horizontalLineTo(22f)
            close()
        }
    }

    val Sliders: ImageVector by lazy {
        strokeIcon("Sliders") {
            moveTo(4f, 6f)
            horizontalLineTo(20f)
            moveTo(4f, 12f)
            horizontalLineTo(20f)
            moveTo(4f, 18f)
            horizontalLineTo(20f)
            moveTo(9f, 4f)
            verticalLineTo(8f)
            moveTo(15f, 10f)
            verticalLineTo(14f)
            moveTo(11f, 16f)
            verticalLineTo(20f)
        }
    }

    val Globe: ImageVector by lazy {
        strokeIcon("Globe") {
            moveTo(12f, 2.5f)
            arcTo(9.5f, 9.5f, 0f, true, true, 11.99f, 2.5f)
            close()
            moveTo(2.5f, 12f)
            horizontalLineTo(21.5f)
            moveTo(12f, 2.5f)
            curveTo(14.5f, 5.5f, 15.5f, 8.7f, 15.5f, 12f)
            curveTo(15.5f, 15.3f, 14.5f, 18.5f, 12f, 21.5f)
            curveTo(9.5f, 18.5f, 8.5f, 15.3f, 8.5f, 12f)
            curveTo(8.5f, 8.7f, 9.5f, 5.5f, 12f, 2.5f)
            close()
        }
    }

    val Maximize: ImageVector by lazy {
        strokeIcon("Maximize") {
            moveTo(8f, 3f)
            horizontalLineTo(5f)
            arcTo(2f, 2f, 0f, false, false, 3f, 5f)
            verticalLineTo(8f)
            moveTo(21f, 8f)
            verticalLineTo(5f)
            arcTo(2f, 2f, 0f, false, false, 19f, 3f)
            horizontalLineTo(16f)
            moveTo(16f, 21f)
            horizontalLineTo(19f)
            arcTo(2f, 2f, 0f, false, false, 21f, 19f)
            verticalLineTo(16f)
            moveTo(3f, 16f)
            verticalLineTo(19f)
            arcTo(2f, 2f, 0f, false, false, 5f, 21f)
            horizontalLineTo(8f)
        }
    }

    val Minimize: ImageVector by lazy {
        strokeIcon("Minimize") {
            moveTo(8f, 3f)
            verticalLineTo(6f)
            arcTo(2f, 2f, 0f, false, true, 6f, 8f)
            horizontalLineTo(3f)
            moveTo(21f, 8f)
            horizontalLineTo(18f)
            arcTo(2f, 2f, 0f, false, true, 16f, 6f)
            verticalLineTo(3f)
            moveTo(16f, 21f)
            verticalLineTo(18f)
            arcTo(2f, 2f, 0f, false, true, 18f, 16f)
            horizontalLineTo(21f)
            moveTo(3f, 16f)
            horizontalLineTo(6f)
            arcTo(2f, 2f, 0f, false, true, 8f, 18f)
            verticalLineTo(21f)
        }
    }

    /** A window with its left panel: the tablet sidebar's 收起 / 展开 toggle. */
    val PanelLeft: ImageVector by lazy {
        strokeIcon("PanelLeft") {
            moveTo(5f, 3f)
            horizontalLineTo(19f)
            arcTo(2f, 2f, 0f, false, true, 21f, 5f)
            verticalLineTo(19f)
            arcTo(2f, 2f, 0f, false, true, 19f, 21f)
            horizontalLineTo(5f)
            arcTo(2f, 2f, 0f, false, true, 3f, 19f)
            verticalLineTo(5f)
            arcTo(2f, 2f, 0f, false, true, 5f, 3f)
            close()
            moveTo(9f, 3f)
            verticalLineTo(21f)
        }
    }

    val Download: ImageVector by lazy {
        strokeIcon("Download") {
            moveTo(21f, 15f)
            verticalLineTo(19f)
            arcTo(2f, 2f, 0f, false, true, 19f, 21f)
            horizontalLineTo(5f)
            arcTo(2f, 2f, 0f, false, true, 3f, 19f)
            verticalLineTo(15f)
            moveTo(7f, 10f)
            lineTo(12f, 15f)
            lineTo(17f, 10f)
            moveTo(12f, 15f)
            verticalLineTo(3f)
        }
    }

    val Trash: ImageVector by lazy {
        strokeIcon("Trash") {
            moveTo(3f, 6f)
            horizontalLineTo(21f)
            moveTo(19f, 6f)
            verticalLineTo(20f)
            arcTo(2f, 2f, 0f, false, true, 17f, 22f)
            horizontalLineTo(7f)
            arcTo(2f, 2f, 0f, false, true, 5f, 20f)
            verticalLineTo(6f)
            moveTo(8f, 6f)
            verticalLineTo(4f)
            arcTo(2f, 2f, 0f, false, true, 10f, 2f)
            horizontalLineTo(14f)
            arcTo(2f, 2f, 0f, false, true, 16f, 4f)
            verticalLineTo(6f)
        }
    }

    val User: ImageVector by lazy {
        strokeIcon("User") {
            moveTo(20f, 21f)
            verticalLineTo(19f)
            arcTo(4f, 4f, 0f, false, false, 16f, 15f)
            horizontalLineTo(8f)
            arcTo(4f, 4f, 0f, false, false, 4f, 19f)
            verticalLineTo(21f)
            moveTo(12f, 3f)
            arcTo(4f, 4f, 0f, true, true, 11.99f, 3f)
            close()
        }
    }

    val EyeOff: ImageVector by lazy {
        strokeIcon("EyeOff") {
            moveTo(17.94f, 17.94f)
            arcTo(10.07f, 10.07f, 0f, false, true, 12f, 20f)
            curveTo(5f, 20f, 1f, 12f, 1f, 12f)
            arcTo(18.45f, 18.45f, 0f, false, true, 6.06f, 6.06f)
            moveTo(9.9f, 4.24f)
            arcTo(9.12f, 9.12f, 0f, false, true, 12f, 4f)
            curveTo(19f, 4f, 23f, 12f, 23f, 12f)
            arcTo(18.5f, 18.5f, 0f, false, true, 20.84f, 15.19f)
            moveTo(1f, 1f)
            lineTo(23f, 23f)
        }
    }

    val Subtitles: ImageVector by lazy {
        strokeIcon("Subtitles") {
            moveTo(3f, 5f)
            horizontalLineTo(21f)
            verticalLineTo(19f)
            horizontalLineTo(3f)
            close()
            moveTo(7f, 13f)
            horizontalLineTo(11f)
            moveTo(14f, 13f)
            horizontalLineTo(17f)
            moveTo(7f, 16f)
            horizontalLineTo(14f)
        }
    }
}
