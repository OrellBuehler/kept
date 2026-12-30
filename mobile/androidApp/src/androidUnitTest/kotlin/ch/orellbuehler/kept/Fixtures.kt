package ch.orellbuehler.kept

import java.io.File

/** A synthetic sample file shared with the tests of the server and the web app. */
fun fixture(path: String): File = File(System.getProperty("kept.fixtures.dir"), path)
