package com.myreader.app.opds

import org.junit.Assert.assertEquals
import org.junit.Test

class OpdsClientUrlTest {

    @Test
    fun `resolveUrl upgrades same-host http to https when base is https`() {
        assertEquals(
            "https://lib.rus.ec/opds/authorsindex",
            OpdsClient.resolveUrl("https://lib.rus.ec/opds", "http://lib.rus.ec/opds/authorsindex"),
        )
    }

    @Test
    fun `resolveUrl upgrades www subdomain http to https when base is https`() {
        assertEquals(
            "https://www.lib.rus.ec/b/12345/fb2",
            OpdsClient.resolveUrl("https://lib.rus.ec/opds", "http://www.lib.rus.ec/b/12345/fb2"),
        )
    }

    @Test
    fun `resolveUrl keeps relative paths on https base`() {
        assertEquals(
            "https://lib.rus.ec/opds/new",
            OpdsClient.resolveUrl("https://lib.rus.ec/opds", "/opds/new"),
        )
    }

    @Test
    fun `resolveUrl keeps http when base is http`() {
        assertEquals(
            "http://192.168.1.10:8080/opds/books",
            OpdsClient.resolveUrl("http://192.168.1.10:8080/opds", "http://192.168.1.10:8080/opds/books"),
        )
    }

    @Test
    fun `resolveUrl does not upgrade http for a different host`() {
        assertEquals(
            "http://other.example.com/file.fb2",
            OpdsClient.resolveUrl("https://lib.rus.ec/opds", "http://other.example.com/file.fb2"),
        )
    }
}
