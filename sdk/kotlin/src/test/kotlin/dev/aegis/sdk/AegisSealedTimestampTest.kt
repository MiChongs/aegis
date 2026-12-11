package dev.aegis.sdk

import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Protocol
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import okhttp3.ResponseBody.Companion.toResponseBody
import okio.Buffer
import org.bouncycastle.math.ec.rfc7748.X25519
import java.security.SecureRandom
import java.util.concurrent.atomic.AtomicLong
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals

/**
 * sealed 档：请求头里的时间戳必须就是拼进载荷 AAD 的那一个。
 *
 * 服务端（middleware/app_gateway.go）用 `X-Aegis-Timestamp` 重拼 AAD 再解密。客户端加密与签名各取一次时间时，
 * 两次之间跨过整秒就差一秒：签名照样通过、解密 40077。这里让时钟每读一次走一秒，逼出那种情况，
 * 再按服务端的做法解开请求。
 */
class AegisSealedTimestampTest {
    private val appKey = "demo_app"
    private val keyId = "atk_test"
    private val serverPrivate = ByteArray(X25519.SCALAR_SIZE).also { X25519.generatePrivateKey(SecureRandom(), it) }
    private val serverPublic = ByteArray(X25519.POINT_SIZE).also { X25519.generatePublicKey(serverPrivate, 0, it, 0) }

    private val config = AegisConfig(
        security = SecuritySpec(
            level = AegisSecurityLevel.SEALED,
            transport = TransportSpec(
                activeKeyId = keyId,
                publicKeys = listOf(PublicTransportKey(keyId = keyId, publicKey = AegisCrypto.encodeBase64Url(serverPublic), status = "active")),
            ),
        ),
    )

    /** 每读一次就走一秒的时钟。 */
    private val ticking = AtomicLong(1_716_175_200_000L)
    private val clock = AegisClock { ticking.getAndAdd(1_000L) }

    private fun send(request: Request): Request {
        var sent: Request? = null
        val client = OkHttpClient.Builder()
            .addInterceptor(AegisTransportInterceptor(appKey, "secret", clock) { config })
            .addInterceptor { chain ->
                sent = chain.request()
                Response.Builder()
                    .request(chain.request())
                    .protocol(Protocol.HTTP_1_1)
                    .code(200)
                    .message("OK")
                    .body("{}".toResponseBody("application/json".toMediaType()))
                    .build()
            }
            .build()
        client.newCall(request).execute().close()
        return sent!!
    }

    /** 服务端的拆包：AAD 里的时间戳与 nonce 取自请求头。 */
    private fun serverOpen(request: Request, payload: String): ByteArray {
        val clientKey = AegisCrypto.decodeBase64Url(request.header("X-Aegis-Client-Key")!!)
        val shared = ByteArray(X25519.POINT_SIZE).also { X25519.calculateAgreement(serverPrivate, 0, clientKey, 0, it, 0) }
        val nonceB64 = request.header("X-Aegis-Nonce")!!
        val aad = AegisCanonical.requestAad(appKey, request.header("X-Aegis-Key-Id")!!, request.method, request.url.encodedPath, request.header("X-Aegis-Timestamp")!!, nonceB64)
        val key = AegisCrypto.deriveKey(shared, AegisCanonical.hkdfSalt(appKey, keyId), aad)
        return AegisCrypto.open(key, AegisCrypto.decodeBase64Url(nonceB64), AegisCrypto.decodeBase64Url(payload), aad)
    }

    @Test
    fun sealedBodyOpensWithTheHeaderTimestamp() {
        val plain = """{"kind":"image"}"""
        val sent = send(
            Request.Builder()
                .url("https://aegis.example/api/v1/apps/$appKey/feedback")
                .post(plain.toRequestBody("application/json".toMediaType()))
                .build(),
        )
        val payload = Buffer().also { sent.body!!.writeTo(it) }.readUtf8()
        assertContentEquals(plain.toByteArray(), serverOpen(sent, payload))
    }

    @Test
    fun sealedQueryOpensWithTheHeaderTimestamp() {
        val sent = send(Request.Builder().url("https://aegis.example/api/v1/apps/$appKey/feedback?page=2&size=20").build())
        val opened = serverOpen(sent, sent.url.queryParameter("_payload")!!)
        assertEquals("page=2&size=20", opened.toString(Charsets.UTF_8))
    }
}
