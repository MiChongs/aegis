# aegis.conf 各站点共用的转发规则（放在 /opt/1panel/www/aegis-ssl/aegis-proxy.inc）
ssl_protocols TLSv1.2 TLSv1.3;
ssl_session_cache shared:aegis_ssl:10m;
ssl_session_timeout 1d;

# 反馈附件、头像等上传
client_max_body_size 100m;

# 1Panel WAF 在 http 层对所有请求跑 access_by_lua，开着「未知网站拦截」时会把不在 1Panel 网站列表里的域名
# 返回「网站不存在」。这些站点手工配置、不进 1Panel 网站列表，防护由 Aegis 自己的防火墙负责，
# 这里用空的 access 阶段替换 WAF 的那一段。
access_by_lua_block { return }

location / {
    proxy_pass http://aegis_k3s_traefik;
    proxy_http_version 1.1;
    proxy_set_header Host $host;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto https;
    proxy_set_header X-Forwarded-Host $host;
    # 一起听是 WebSocket；AI 对话是流式响应（SSE）：不缓冲、长连接
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection $aegis_connection_upgrade;
    proxy_buffering off;
    proxy_request_buffering off;
    proxy_read_timeout 3600s;
    proxy_send_timeout 3600s;
}
