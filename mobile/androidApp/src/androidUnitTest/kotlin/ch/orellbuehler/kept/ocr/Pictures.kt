package ch.orellbuehler.kept.ocr

import java.io.File

/** A picture from a file. The class that reads it is part of Java but not of Android, so the compiler does not know it here. */
fun picture(file: File): Pixels {
    val image = Class.forName("javax.imageio.ImageIO").getMethod("read", File::class.java).invoke(null, file)
    val int = Int::class.javaPrimitiveType

    fun size(name: String) = image.javaClass.getMethod(name).invoke(image) as Int
    val width = size("getWidth")
    val height = size("getHeight")
    val pixels = IntArray(width * height)
    image.javaClass
        .getMethod("getRGB", int, int, int, int, IntArray::class.java, int, int)
        .invoke(image, 0, 0, width, height, pixels, 0, width)
    return Pixels(width, height, pixels)
}

fun readerModels(): ReaderModels {
    fun asset(name: String) = File("src/androidMain/assets/ocr", name)
    return ReaderModels(asset("lines.onnx").readBytes(), asset("letters.onnx").readBytes(), asset("letters.txt").readText().trim())
}
