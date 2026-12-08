package dev.orbit.selfhosted.core.invitation

import com.google.zxing.BarcodeFormat
import com.google.zxing.EncodeHintType
import com.google.zxing.qrcode.QRCodeWriter
import com.google.zxing.qrcode.decoder.ErrorCorrectionLevel

/** Square module matrix (true = dark) with a 4-module quiet zone, encoded locally on the device. */
class QrMatrix(val size: Int, private val modules: BooleanArray) {
    operator fun get(x: Int, y: Int): Boolean = modules[y * size + x]
}

fun encodeQrMatrix(content: String): QrMatrix {
    require(content.isNotEmpty() && content.length <= 2048)
    val hints = mapOf(
        EncodeHintType.ERROR_CORRECTION to ErrorCorrectionLevel.M,
        EncodeHintType.MARGIN to 4,
        EncodeHintType.CHARACTER_SET to "UTF-8",
    )
    // Width/height 0 makes zxing return exactly one cell per module.
    val bits = QRCodeWriter().encode(content, BarcodeFormat.QR_CODE, 0, 0, hints)
    val size = bits.width
    check(bits.height == size)
    val modules = BooleanArray(size * size) { index -> bits.get(index % size, index / size) }
    return QrMatrix(size, modules)
}
