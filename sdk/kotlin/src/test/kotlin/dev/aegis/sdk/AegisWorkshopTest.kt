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

class AegisWorkshopTest {
    @Test
    fun workshopUsesAuthenticatedRequestsAndPreservesTheDesign() {
        MockWebServer().use { server ->
            server.start()
            repeat(4) {
                server.enqueue(MockResponse().setBody("""{"code":200,"message":"ok","data":{}}"""))
            }
            val api = AegisClient.builder(server.url("/").toString(), "test")
                .tokenStore(AegisTokenStore.inMemory().apply { save("sample", "sample-refresh") })
                .dnsOverHttps(false)
                .retryPolicy(AegisRetryPolicy.NONE)
                .build().engagement
            val design = buildJsonObject {
                put("nameStyle", buildJsonObject { put("color", "#8899AA") })
            }
            val root = "/api/v1/apps/test/cosmetics/workshop"
            fun checkRequest(method: String, path: String, expectedBody: String? = null) {
                val request = assertNotNull(server.takeRequest(2, TimeUnit.SECONDS))
                assertEquals(method, request.method)
                assertEquals(path, request.path)
                assertEquals("Bearer sample", request.getHeader("Authorization"))
                if (expectedBody == null) {
                    assertEquals(0L, request.bodySize)
                } else {
                    assertEquals(Json.parseToJsonElement(expectedBody), Json.parseToJsonElement(request.body.readUtf8()))
                }
            }

            api.cosmeticWorkshop()
            checkRequest("GET", root)
            api.createWorkshopItem("name_style", "星空", design)
            checkRequest("POST", "$root/items", """{"slot":"name_style","name":"星空","design":$design}""")
            api.updateWorkshopItem(Long.MAX_VALUE, "星河", design)
            checkRequest("PUT", "$root/items/${Long.MAX_VALUE}", """{"name":"星河","design":$design}""")
            api.deleteWorkshopItem(Long.MAX_VALUE)
            checkRequest("DELETE", "$root/items/${Long.MAX_VALUE}")

            assertFailsWith<IllegalArgumentException> { api.updateWorkshopItem(-1, "星河", design) }
            assertFailsWith<IllegalArgumentException> { api.deleteWorkshopItem(0) }
            assertEquals(4, server.requestCount)
        }
    }
}
