package com.myreader.app.opds

import org.junit.Assert.assertEquals
import org.junit.Test

class OpdsCredentialsTest {

    private val cases = listOf(
        Triple("https://opds.example.org/opds", "https://opds.example.org/covers/1.jpg", true),
        Triple("https://OPDS.example.org/opds", "https://opds.EXAMPLE.org/c.jpg", true),
        Triple("https://example.org/opds", "https://cdn.example.org/c.jpg", true),
        Triple("https://www.example.org/opds", "https://example.org/c.jpg", true),
        Triple("https://example.org/opds", "https://www.example.org/c.jpg", true),
        Triple("https://opds.example.org/opds", "https://example.org/c.jpg", false),
        Triple("https://opds.example.org/opds", "https://evil.test/c.jpg", false),
        Triple("https://example.org/opds", "https://notexample.org/c.jpg", false),
        Triple("https://example.org/opds", "http://example.org/c.jpg", false),
        Triple("http://example.org/opds", "https://example.org/c.jpg", true),
        Triple("http://192.168.1.10:8080/opds", "http://192.168.1.10:8080/b/1/fb2", true),
        Triple("", "https://example.org/c.jpg", false),
        Triple("::not a url", "https://example.org/c.jpg", false),
    )

    @Test
    fun `credentials are sent only to catalog host or its subdomains without downgrade`() {
        for ((catalog, target, expected) in cases) {
            assertEquals(
                "credentialsAllowedFor($catalog, $target)",
                expected,
                OpdsClient.credentialsAllowedFor(catalog, target),
            )
        }
    }
}
