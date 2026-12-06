package dev.aegis.sdk

import com.sun.net.httpserver.HttpExchange
import com.sun.net.httpserver.HttpServer
import java.net.InetSocketAddress
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicReference
import kotlin.test.AfterTest
import kotlin.test.BeforeTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

/**
 * 登录无法延续时的收尾：刷新令牌换不出新令牌（40102–40105）就清掉本地令牌并回调一次 onSessionExpired；
 * 网络失败与服务端暂时不可用（50320）不清；退出登录无论服务端成败都清本地。
 * 对本机的 JDK HttpServer 跑（standard 档，免包装）。
 */
class AegisSessionEndTest {

    private lateinit var server: HttpServer
    private val refreshReply = AtomicReference<Pair<Int, String>>()
    private val refreshes = AtomicInteger()

    private val port get() = server.address.port

    @BeforeTest
    fun start() {
        server = HttpServer.create(InetSocketAddress("127.0.0.1", 0), 0)
        server.executor = Executors.newFixedThreadPool(8)
        server.createContext("/") { exchange ->
            val path = exchange.requestURI.path
            val auth = exchange.requestHeaders.getFirst("Authorization").orEmpty()
            when {
                path.endsWith("/config") -> exchange.reply(
                    200,
                    """{"code":200,"data":{"security":{"level":"standard"},"serverTime":{"unix":${System.currentTimeMillis() / 1000}}}}""",
                )
                path.endsWith("/auth/refresh") -> {
                    refreshes.incrementAndGet()
                    val (status, body) = refreshReply.get()
                    exchange.reply(status, body)
                }
                path.endsWith("/auth/logout") -> exchange.reply(200, """{"code":50320,"message":"登录服务暂时不可用，请稍后再试"}""")
                path.endsWith("/me") ->
                    if (auth == "Bearer stale") exchange.reply(200, """{"code":40100,"message":"登录状态已失效，请重新登录"}""")
                    else exchange.reply(200, """{"code":200,"data":{"ok":true}}""")
                else -> exchange.reply(404, "")
            }
        }
        server.start()
    }

    @AfterTest
    fun stop() = server.stop(0)

    private class Calls {
        val expired = AtomicInteger()
        val signedOut = AtomicInteger()
    }

    private fun client(tokens: AegisTokenStore, calls: Calls): AegisClient = AegisClient.builder("http://127.0.0.1:$port", "k")
        .tokenStore(tokens)
        .dnsOverHttps(false)
        .retryPolicy(AegisRetryPolicy(maxAttempts = 1, baseDelayMillis = 10))
        .onSessionExpired { calls.expired.incrementAndGet() }
        .onSignedOut { calls.signedOut.incrementAndGet() }
        .build()
        .also { it.config() }

    @Test
    fun revokedRefreshClearsTokensAndNotifiesOnce() {
        refreshReply.set(200 to """{"code":40104,"message":"登录状态已失效，请重新登录"}""")
        val tokens = AegisTokenStore.inMemory().apply { save("stale", "r-old") }
        val calls = Calls()
        val failure = assertFailsWith<AegisException> { client(tokens, calls).me.summary() }

        assertEquals(40104, failure.code)
        assertEquals(AegisException.Kind.AUTH, failure.kind)
        assertTrue(failure.isSessionEnded)
        assertFalse(failure.isSignedOut)
        assertEquals("登录状态已失效，请重新登录", failure.message)
        assertNull(tokens.accessToken())
        assertNull(tokens.refreshToken())
        assertEquals(1, calls.expired.get())
        assertEquals(0, calls.signedOut.get())
    }

    @Test
    fun unavailableRefreshKeepsTokens() {
        refreshReply.set(503 to """{"code":50320,"message":"登录服务暂时不可用，请稍后再试"}""")
        val tokens = AegisTokenStore.inMemory().apply { save("stale", "r-old") }
        val calls = Calls()
        val failure = assertFailsWith<AegisException> { client(tokens, calls).me.summary() }

        assertEquals(50320, failure.code)
        assertFalse(failure.isSessionEnded)
        assertEquals("stale", tokens.accessToken())
        assertEquals("r-old", tokens.refreshToken())
        assertEquals(0, calls.expired.get())
    }

    @Test
    fun gatewayErrorPageDuringRefreshKeepsTokens() {
        refreshReply.set(502 to "<html>502 Bad Gateway</html>")
        val tokens = AegisTokenStore.inMemory().apply { save("stale", "r-old") }
        val calls = Calls()
        val failure = assertFailsWith<AegisException> { client(tokens, calls).me.summary() }

        assertEquals(AegisException.Kind.NETWORK, failure.kind)
        assertEquals(502, failure.httpStatus)
        assertEquals("服务暂时不可用，请稍后重试", failure.message)
        assertNotNull(tokens.refreshToken())
        assertEquals(0, calls.expired.get())
    }

    @Test
    fun logoutClearsLocalTokensEvenWhenServerFails() {
        val tokens = AegisTokenStore.inMemory().apply { save("fresh", "r") }
        val calls = Calls()
        assertFailsWith<AegisException> { client(tokens, calls).auth.logout() }
        assertNull(tokens.accessToken())
        assertNull(tokens.refreshToken())
    }

    @Test
    fun sessionEndCodesAreAuthWithReauthWithoutCatalog() {
        for (code in listOf(40102, 40103, 40104, 40105, 40130, 40131)) {
            val failure = AegisException.fromCode(code, "")
            assertEquals(AegisException.Kind.AUTH, failure.kind, "code $code")
            assertEquals(AegisRecovery.REAUTH, failure.recovery, "code $code")
            assertTrue(failure.isSessionEnded, "code $code")
            assertFalse(failure.isRetryableWithRefresh, "code $code")
        }
        val expired = AegisException.fromCode(40100, "")
        assertTrue(expired.isRetryableWithRefresh)
        assertFalse(expired.isSessionEnded)
    }

    private fun HttpExchange.reply(status: Int, body: String) {
        val bytes = body.toByteArray()
        responseHeaders.add("Content-Type", if (body.startsWith("<")) "text/html" else "application/json")
        sendResponseHeaders(status, bytes.size.toLong())
        responseBody.use { it.write(bytes) }
    }
}
