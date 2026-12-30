package dev.aegis.sdk

import com.sun.net.httpserver.HttpServer
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import java.net.InetSocketAddress
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit
import kotlin.test.AfterTest
import kotlin.test.BeforeTest
import kotlin.test.Test
import kotlin.test.assertEquals

/** 发布中心：新增的定向参数按约定的名字发出去，不传时请求与从前一致。 */
class AegisReleaseTest {

    private lateinit var server: HttpServer
    private lateinit var releases: AegisReleaseApi

    /** 收到的发布中心请求：查询串与请求体。 */
    private val requests = LinkedBlockingQueue<Pair<String, String>>()

    @BeforeTest
    fun start() {
        server = HttpServer.create(InetSocketAddress("127.0.0.1", 0), 0)
        server.createContext("/") { exchange ->
            val body = exchange.requestBody.readBytes().toString(Charsets.UTF_8)
            val data = if (exchange.requestURI.path.endsWith("/config")) {
                """{"security":{"level":"standard"},"serverTime":{"unix":${System.currentTimeMillis() / 1000}}}"""
            } else {
                requests.add(exchange.requestURI.query.orEmpty() to body)
                "{}"
            }
            val reply = """{"code":200,"data":$data}""".toByteArray()
            exchange.responseHeaders.add("Content-Type", "application/json")
            exchange.sendResponseHeaders(200, reply.size.toLong())
            exchange.responseBody.use { it.write(reply) }
        }
        server.start()
        releases = AegisClient.builder("http://127.0.0.1:${server.address.port}", "demo_app").build().releases
    }

    @AfterTest
    fun stop() = server.stop(0)

    private fun request(): Pair<String, String> = checkNotNull(requests.poll(5, TimeUnit.SECONDS)) { "没有收到请求" }

    private fun query(): Map<String, String> =
        request().first.split("&").associate { it.substringBefore("=") to it.substringAfter("=") }

    @Test
    fun `check sends targeting facts and custom attributes`() {
        releases.check(
            versionCode = 7, versionName = "1.2.0", osName = "iOS", osVersionName = "17.4", brand = "Apple",
            attributes = mapOf("store" to "official"),
        )
        assertEquals(
            mapOf(
                "versionCode" to "7", "platform" to "android", "versionName" to "1.2.0", "osName" to "iOS",
                "osVersionName" to "17.4", "brand" to "Apple", "attr.store" to "official",
            ),
            query(),
        )
    }

    @Test
    fun `omitted parameters are not sent`() {
        releases.check(7)
        assertEquals(setOf("versionCode", "platform"), query().keys)
        releases.latest()
        assertEquals(setOf("platform"), query().keys)
        releases.latest(environment = AegisReleaseEnvironment(brand = "HUAWEI", attributes = mapOf("a" to "1")))
        assertEquals(setOf("platform", "brand", "attr.a"), query().keys)
    }

    @Test
    fun `event carries the source environment`() {
        releases.reportEvent(12, "installed", versionCode = 7, osVersion = 34, brand = "HUAWEI")
        val body = Json.parseToJsonElement(request().second).jsonObject
        assertEquals(
            mapOf("releaseId" to "12", "event" to "installed", "versionCode" to "7", "osVersion" to "34", "brand" to "HUAWEI"),
            body.mapValues { it.value.jsonPrimitive.content },
        )
    }
}
