//! TOOLS.md 必须与代码一致；增删或改名工具后用 `AEGIS_UPDATE_TOOLS_DOC=1 cargo test --test tools_doc` 重新生成。

mod common;

use std::path::Path;

use aegis_mcp::server::tools_markdown;

#[tokio::test]
async fn tools_doc_is_current() {
    let h = common::Harness::new().await;
    let expected = tools_markdown(&h.server);
    let path = Path::new(env!("CARGO_MANIFEST_DIR")).join("TOOLS.md");
    if std::env::var_os("AEGIS_UPDATE_TOOLS_DOC").is_some() {
        std::fs::write(&path, &expected).expect("写入 TOOLS.md");
        return;
    }
    let actual = std::fs::read_to_string(&path).unwrap_or_default().replace("\r\n", "\n");
    assert!(actual == expected, "TOOLS.md 过期：运行 AEGIS_UPDATE_TOOLS_DOC=1 cargo test --test tools_doc");
}
