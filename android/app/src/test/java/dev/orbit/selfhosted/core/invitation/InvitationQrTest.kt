package dev.orbit.selfhosted.core.invitation

import com.google.zxing.BinaryBitmap
import com.google.zxing.RGBLuminanceSource
import com.google.zxing.common.HybridBinarizer
import com.google.zxing.qrcode.QRCodeReader
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class InvitationQrTest {
    @Test
    fun encodesLinkWithQuietZoneAndDecodesBack() {
        val link = orbitInviteLink(
            "https://orbit.example.invalid",
            "c72afe01-00b0-4000-8000-000000000001",
            "SyntheticInviteCode_Ab",
        )
        val matrix = encodeQrMatrix(link)

        // Four light modules of quiet zone, then the top-left finder pattern begins.
        for (i in 0 until 4) assertFalse(matrix[i, i])
        assertTrue(matrix[4, 4])

        val scale = 4
        val side = matrix.size * scale
        val pixels = IntArray(side * side) { index ->
            val x = (index % side) / scale
            val y = (index / side) / scale
            if (matrix[x, y]) 0xFF000000.toInt() else 0xFFFFFFFF.toInt()
        }
        val bitmap = BinaryBitmap(HybridBinarizer(RGBLuminanceSource(side, side, pixels)))
        assertEquals(link, QRCodeReader().decode(bitmap).text)
    }
}
