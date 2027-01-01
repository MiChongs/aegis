package dev.aegis.sdk

import java.util.concurrent.TimeUnit
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertNotNull
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer

class AegisResponsesTest {
    @Test
    fun conversationAndItemRoutes() {
        MockWebServer().use { server ->
            server.start()
            val relay = AegisClient.builder(server.url("/").toString(), "test")
                .dnsOverHttps(false).retryPolicy(AegisRetryPolicy.NONE).build().ai.relay("sample")
            fun verify(method: String, suffix: String, action: () -> AegisAIResult) {
                server.enqueue(MockResponse().setBody("{}"))
                action()
                val request = assertNotNull(server.takeRequest(2, TimeUnit.SECONDS))
                assertEquals(method, request.method)
                assertEquals("/api/ai/v1/conversations$suffix", request.path)
            }
            val body = buildJsonObject { put("model", "demo") }
            verify("POST", "") { relay.createConversation() }
            verify("GET", "/conv_1") { relay.getConversation("conv_1") }
            verify("POST", "/conv_1") { relay.updateConversation("conv_1", body) }
            verify("POST", "/conv_1/items") { relay.addConversationItems("conv_1", body) }
            verify("GET", "/conv_1/items?limit=3") { relay.conversationItems("conv_1", mapOf("limit" to "3")) }
            verify("GET", "/conv_1/items/msg_1") { relay.getConversationItem("conv_1", "msg_1") }
            verify("DELETE", "/conv_1/items/msg_1") { relay.deleteConversationItem("conv_1", "msg_1") }
            verify("DELETE", "/conv_1") { relay.deleteConversation("conv_1") }
            assertFailsWith<IllegalArgumentException> { relay.getConversationItem("conv_1", "../other") }
        }
    }

    @Test
    fun responseLifecycleAndResume() {
        MockWebServer().use { server ->
            server.start()
            val relay = AegisClient.builder(server.url("/").toString(), "test")
                .dnsOverHttps(false).retryPolicy(AegisRetryPolicy.NONE).build().ai.relay("sample")
            val payload = buildJsonObject { put("model", "demo"); put("input", "你好") }
            fun enqueue(body: String = """{"id":"resp_1","status":"completed","output":[]}""") {
                server.enqueue(MockResponse().setHeader("X-Aegis-Request-No", "AIG1").setBody(body))
            }
            fun verify(method: String, suffix: String) {
                val request = assertNotNull(server.takeRequest(2, TimeUnit.SECONDS))
                assertEquals("Bearer sample", request.getHeader("Authorization"))
                assertEquals(method, request.method)
                assertEquals("/api/ai/v1/responses$suffix", request.path)
            }
            enqueue()
            assertEquals("AIG1", relay.response(payload).requestNo)
            verify("POST", "")
            enqueue()
            relay.getResponse("resp_1")
            verify("GET", "/resp_1")
            enqueue("""{"data":[]}""")
            relay.responseInputItems("resp_1", mapOf("after" to "msg_2"))
            verify("GET", "/resp_1/input_items?after=msg_2")
            enqueue()
            relay.compactResponse(payload)
            verify("POST", "/compact")
            enqueue("""{"input_tokens":432}""")
            assertEquals(Json.parseToJsonElement("432"), relay.countResponseInputTokens(payload).body?.get("input_tokens"))
            verify("POST", "/input_tokens")
            val events = mutableListOf<String>()
            val terminal = "event: response.incomplete\ndata: {\"type\":\"response.incomplete\",\"response\":{\"status\":\"incomplete\"}}\n\n"
            enqueue(": ping\n\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"a\"}\n\n" + terminal)
            assertEquals("AIG1", relay.responseStream(payload) { type, _ -> events += type })
            verify("POST", "")
            assertEquals(listOf("response.output_text.delta", "response.incomplete"), events)
            enqueue(terminal)
            relay.resumeResponse("resp_1", 7) { _, _ -> }
            verify("GET", "/resp_1?stream=true&starting_after=7")
            enqueue()
            relay.cancelResponse("resp_1")
            verify("POST", "/resp_1/cancel")
            enqueue("""{"deleted":true}""")
            relay.deleteResponse("resp_1")
            verify("DELETE", "/resp_1")
            enqueue("data: {\"type\":\"response.created\"}\n\n")
            assertFailsWith<AegisException> { relay.responseStream(payload) { _, _ -> } }
            enqueue("event: error\ndata: {\"type\":\"error\",\"message\":\"错误\"}\n\n")
            assertFailsWith<AegisException> { relay.responseStream(payload) { _, _ -> } }
            assertFailsWith<IllegalArgumentException> { relay.getResponse("../other") }
        }
    }
}
