package aegis.risk.cep;

import org.junit.jupiter.api.Test;

import static org.junit.jupiter.api.Assertions.assertEquals;

class RiskEventKeyTest {

    static RiskEvent ev(long user, String account) {
        RiskEvent e = new RiskEvent();
        e.appId = 7;
        e.userId = user;
        e.account = account;
        return e;
    }

    @Test
    void accountKeyMergesBoundLoginNames() {
        // 同一个账号用登录名、邮箱、手机号：都归成 #ID
        assertEquals("7:#42", ev(42, "Alice").key("account"));
        assertEquals("7:#42", ev(42, "alice@example.com").key("account"));
        assertEquals("7:#42", ev(42, "13800000000").key("account"));
        // 没有账号 ID：小写登录名；以 # 开头的补一个 #，撞不上 #ID
        assertEquals("7:bob", ev(0, "Bob").key("account"));
        assertEquals("7:##42", ev(0, "#42").key("account"));
        assertEquals("", ev(0, "").key("account"));
    }

    @Test
    void ipKeySplitsSharedEgressByDevice() {
        // 国内运营商共享出口：事件带了 ip_key（地址#d:设备码），按它分组
        RiskEvent shared = ev(0, "");
        shared.ip = "223.104.196.131";
        shared.ipKey = "223.104.196.131#d:dev-a";
        shared.ipShared = true;
        assertEquals("7:223.104.196.131#d:dev-a", shared.key("ip"));
        assertEquals("true", shared.field("ip_shared"));
        // 没有 ip_key（普通地址、没带设备码、旧事件）：按地址
        RiskEvent plain = ev(0, "");
        plain.ip = "203.0.113.7";
        assertEquals("7:203.0.113.7", plain.key("ip"));
        plain.ipKey = null;
        assertEquals("7:203.0.113.7", plain.key("ip"));
        assertEquals("", ev(0, "").key("ip"));
    }
}
