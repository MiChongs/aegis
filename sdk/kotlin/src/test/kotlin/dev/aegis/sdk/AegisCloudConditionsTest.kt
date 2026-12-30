package dev.aegis.sdk

import java.io.File
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertTrue
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import okhttp3.Interceptor
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.MultipartBody
import okhttp3.Protocol
import okhttp3.Request
import okhttp3.Response
import okhttp3.ResponseBody.Companion.toResponseBody
import okio.Buffer

/** 在 SDK 生成请求后取出方法、路径和请求体。所有响应都由本地拦截器提供。 */
class AegisCloudConditionsTest {
    private val requests = mutableListOf<Request>()
    private var responseCode = 200
    private val client = AegisClient.builder("https://unit.invalid", "test")
        .tokenStore(AegisTokenStore.inMemory().apply { save("sample", "sample-refresh") })
        .dnsOverHttps(false)
        .retryPolicy(AegisRetryPolicy.NONE)
        .engine(Interceptor { chain ->
            val request = chain.request()
            requests += request
            val envelope = buildJsonObject {
                put("code", responseCode)
                put("message", "隔离测试")
                put("data", buildJsonObject { put("id", 123L) })
            }
            Response.Builder().request(request).protocol(Protocol.HTTP_1_1)
                .code(if (responseCode == 200) 200 else responseCode / 100).message("sample")
                .body(envelope.toString().toResponseBody("application/json".toMediaType())).build()
        })
        .build()

    @Test
    fun conditionalDeleteUsesASeparateRouteAndBothIdentifiers() {
        for (permanent in listOf(false, true)) {
            requests.clear()
            client.cloud.deleteIfCurrent("notes.images", "photo.jpg", Long.MAX_VALUE, 7, permanent)
            val request = requests.single()
            assertEquals("POST", request.method)
            assertEquals("/api/v1/apps/test/cloud/items/notes.images/photo.jpg/delete-if-current", request.url.encodedPath)
            assertEquals(null, request.url.query)
            val json = Buffer().also { requireNotNull(request.body).writeTo(it) }.readUtf8()
            assertEquals(
                buildJsonObject {
                    put("itemId", Long.MAX_VALUE)
                    put("ifRevision", 7L)
                    put("permanent", permanent)
                },
                Json.parseToJsonElement(json),
            )
        }
    }

    @Test
    fun aConflictOrMissingRouteNeverTriggersAnUnconditionalDelete() {
        for (code in listOf(40965, 40465, 40400)) {
            requests.clear()
            responseCode = code
            val error = assertFailsWith<AegisException> {
                client.cloud.deleteIfCurrent("ledger.images", "photo", 9, 1, permanent = true)
            }
            assertEquals(code, error.code)
            assertEquals("POST", requests.single().method)
            assertTrue(requests.single().url.encodedPath.endsWith("/delete-if-current"))
        }
    }

    @Test
    fun invalidTargetsAreRejectedBeforeSending() {
        for (bad in listOf(-1L, 0L)) {
            assertFailsWith<IllegalArgumentException> { client.cloud.deleteIfCurrent("notes", "image", bad, 1) }
            assertFailsWith<IllegalArgumentException> { client.cloud.deleteIfCurrent("notes", "image", 1, bad) }
        }
        assertFailsWith<IllegalArgumentException> { client.cloud.deleteIfCurrent("notes", "../photo", 1, 1) }
        assertFailsWith<IllegalArgumentException> { client.cloud.deleteIfCurrent("n/items", "photo", 1, 1) }
        assertTrue(requests.isEmpty())
    }

    @Test
    fun multipartUploadKeepsTheAttemptMetadataAndCreationCondition() {
        val data = byteArrayOf(4, 8, 15, 16, 23, 42)
        val file = File.createTempFile("cloud-", ".jpg", File("scratchpad").apply { mkdirs() })
        try {
            file.writeBytes(data)
            val metadata = buildJsonObject { put("attempt", "隔离样本") }
            client.cloud.uploadWithMetadata("notes.images", "photo", file, metadata, ifRevision = 0L, contentType = "image/jpeg")
            val request = requests.single()
            assertEquals("/api/v1/apps/test/cloud/items/notes.images/photo/upload", request.url.encodedPath)
            val body = request.body as MultipartBody
            fun field(name: String): String {
                val part = body.parts.single { it.headers?.get("Content-Disposition") == "form-data; name=\"$name\"" }
                return Buffer().also { part.body.writeTo(it) }.readUtf8()
            }
            assertEquals("0", field("ifRevision"))
            assertEquals(metadata, Json.parseToJsonElement(field("metadata")))
            assertEquals("image/jpeg", field("contentType"))
            val image = body.parts.single { it.headers?.get("Content-Disposition")?.contains("filename=") == true }
            assertContentEquals(data, Buffer().also { image.body.writeTo(it) }.readByteArray())
            requests.clear()
            client.cloud.upload("notes.images", "photo", file)
            assertEquals(1, (requests.single().body as MultipartBody).parts.size)
        } finally {
            file.delete()
        }
    }
}
