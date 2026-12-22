// 浏览器端安装包解析：样本由代码拼出最小结构，取值与服务端 pkg/pkginspect/formats_test.go 相同，两边规则不一致时有一边会红。
//
//   bun run test

import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { createRequire, registerHooks } from "node:module";
import { describe, it } from "node:test";
import { crc32, deflateRawSync, deflateSync, gzipSync, inflateSync, zstdCompressSync } from "node:zlib";

// 这批模块互相引用时不带扩展名（交给打包器解析），Node 直接跑要补上 .ts；类型由 TypeScript 自己擦掉。
const ts = createRequire(import.meta.url)("typescript");
registerHooks({
  resolve(specifier, context, next) {
    const local = /^\.\.?\//.test(specifier) && context.parentURL?.includes("/package-inspector/") && !/\.\w+$/.test(specifier);
    return next(local ? `${specifier}.ts` : specifier, context);
  },
  load(url, context, next) {
    if (!url.includes("/src/lib/package-inspector/")) return next(url, context);
    const { outputText } = ts.transpileModule(readFileSync(new URL(url), "utf8"), { compilerOptions: { target: "ES2022", module: "ESNext" } });
    return { format: "module", source: outputText, shortCircuit: true };
  }
});
const { inspectPackage } = await import("../src/lib/package-inspector/inspect.ts");
const { parseXml } = await import("../src/lib/package-inspector/xml.ts");
const { decodeXz } = await import("../src/lib/package-inspector/xz.ts");

const demoApk = readFileSync(new URL("../../pkg/pkginspect/testdata/inspect-demo-1.4.2-arm64-v8a.apk", import.meta.url));

const inspect = (bytes, name) => inspectPackage(new File([bytes], name));
const pick = (info, ...keys) => keys.map((key) => info[key]);
const u16 = (n) => Buffer.from([n & 0xff, (n >> 8) & 0xff]);
const u32 = (n) => Buffer.from(new Uint32Array([n]).buffer);
const be32 = (n) => u32(n).reverse();
const be64 = (n) => Buffer.concat([be32(0), be32(n)]);
const padded = (bytes, size, fill = 0) => Buffer.concat([bytes, Buffer.alloc((size - (bytes.length % size)) % size, fill)]);
const iconBytes = async (info) => Buffer.from(await (await fetch(info.icon.src)).arrayBuffer());

function zipOf(files, { stored = false } = {}) {
  const local = [];
  const central = [];
  let offset = 0;
  for (const [name, content] of Object.entries(files)) {
    const body = Buffer.from(content);
    const data = stored ? body : deflateRawSync(body);
    const path = Buffer.from(name);
    const common = Buffer.concat([u16(0), u16(stored ? 0 : 8), u32(0), u32(crc32(body)), u32(data.length), u32(body.length), u16(path.length), u16(0)]);
    local.push(u32(0x04034b50), u16(20), common, path, data);
    central.push(u32(0x02014b50), u16(20), u16(20), common, u16(0), u16(0), u16(0), u32(0), u32(offset), path);
    offset += 30 + path.length + data.length;
  }
  const directory = Buffer.concat(central);
  const count = Object.keys(files).length;
  return Buffer.concat([...local, directory, u32(0x06054b50), u32(0), u16(count), u16(count), u32(directory.length), u32(offset), u16(0)]);
}

// ── protobuf 清单 ──

function varint(n) {
  const out = [];
  while (n > 0x7f) {
    out.push((n % 128) | 0x80);
    n = Math.floor(n / 128);
  }
  return Buffer.from([...out, n]);
}
const pb = (field, body) => Buffer.concat([varint(field * 8 + 2), varint(Buffer.from(body).length), Buffer.from(body)]);
const pbText = (name, value) => pb(4, Buffer.concat([pb(2, name), pb(3, value)]));
const pbInt = (name, value) => pb(4, Buffer.concat([pb(2, name), pb(6, pb(7, Buffer.concat([varint(6 * 8), varint(value)])))]));
const pbNode = (name, ...parts) => pb(1, Buffer.concat([pb(3, name), ...parts]));

const aab = zipOf({
  "BundleConfig.pb": "",
  "base/manifest/AndroidManifest.xml": pbNode(
    "manifest",
    pbText("package", "com.example.aab"),
    pbInt("versionCode", 1040299),
    pbText("versionName", "1.4.2"),
    pb(5, pbNode("uses-sdk", pbInt("minSdkVersion", 24), pbText("targetSdkVersion", "35"))),
    pb(5, pbNode("uses-permission", pbText("name", "android.permission.INTERNET"))),
    pb(5, pbNode("application", pbText("label", "@string/app_name")))
  ),
  "base/lib/arm64-v8a/libdemo.so": "x",
  "base/lib/armeabi-v7a/libdemo.so": "x"
});

describe("Android", () => {
  it("AAB 读 protobuf 清单", async () => {
    const info = await inspect(aab, "demo.aab");
    assert.deepEqual(pick(info, "kind", "packageName", "versionName", "versionCode", "minSdk", "targetSdk", "minOsLabel", "appName"), ["aab", "com.example.aab", "1.4.2", 1040299, 24, 35, "Android 7.0（API 24）", undefined]);
    assert.deepEqual(info.nativeAbis, ["arm64-v8a", "armeabi-v7a"]);
    assert.deepEqual(info.permissions, ["android.permission.INTERNET"]);
  });

  it("AAB 清单嵌套过深时只提醒", async () => {
    let node = pbNode("x");
    for (let i = 0; i < 2000; i++) node = pbNode("x", pb(5, node));
    const info = await inspect(zipOf({ "base/manifest/AndroidManifest.xml": node }), "deep.aab");
    assert.ok(info.warnings.includes("没有找到可解析的清单"));
  });

  it("普通 APK 行为不变", async () => {
    const info = await inspect(demoApk, "demo.apk");
    assert.deepEqual(pick(info, "kind", "packageName", "versionName", "versionCode", "abi", "warnings"), ["apk", "com.example.inspect", "1.4.2", 42, "arm64-v8a", []]);
  });

  const split = zipOf({ "lib/x86_64/libdemo.so": "x" }, { stored: true });
  const bundles = {
    "demo.apks": zipOf({ "splits/base-master.apk": demoApk, "splits/base-x86_64.apk": split, "splits/base-xxhdpi.apk": split, "toc.pb": "" }, { stored: true }),
    "demo.xapk": zipOf({
      "com.example.inspect.apk": demoApk,
      "config.x86_64.apk": split,
      "manifest.json": JSON.stringify({ package_name: "com.example.inspect", split_apks: [{ file: "com.example.inspect.apk", id: "base" }, { file: "config.x86_64.apk", id: "config.x86_64" }] })
    }),
    "demo.apkm": zipOf({ "base.apk": demoApk, "split_config.x86_64.apk": split, "info.json": '{"pname":"com.example.inspect"}' }, { stored: true })
  };
  for (const [name, bytes] of Object.entries(bundles)) {
    it(`${name} 取主包信息并合并架构`, async () => {
      const info = await inspect(bytes, name);
      assert.deepEqual(pick(info, "kind", "platform", "packageName", "versionName", "versionCode", "abi"), ["apks", "android", "com.example.inspect", "1.4.2", 42, "universal"]);
      assert.deepEqual(info.nativeAbis, ["arm64-v8a", "x86_64"]);
      assert.equal(info.signer?.scheme, "v3");
    });
  }

  it("主包损坏时用 XAPK 清单补上", async () => {
    const manifest = { package_name: "com.example.x", name: "Demo", version_code: "77", version_name: "7.7.0", min_sdk_version: "24" };
    const info = await inspect(zipOf({ "base.apk": "broken", "split_config.arm64_v8a.apk": split, "manifest.json": JSON.stringify(manifest) }, { stored: true }), "demo.xapk");
    assert.deepEqual(pick(info, "packageName", "appName", "versionName", "versionCode", "minSdk", "abi"), ["com.example.x", "Demo", "7.7.0", 77, 24, "arm64-v8a"]);
    assert.ok(info.warnings.some((w) => w.includes("无法解析")));
  });
});

describe("HarmonyOS 与 uni-app", () => {
  it(".app 读 pack.info 与入口模块", async () => {
    const hap = (label, abi) =>
      zipOf({
        "module.json": JSON.stringify({ app: { bundleName: "com.example.hap", versionName: "2.0.1", versionCode: 2000100, minAPIVersion: 12, targetAPIVersion: 14, label } }),
        [`libs/${abi}/libx.so`]: "x"
      });
    const pack = {
      summary: { app: { bundleName: "com.example.hap", version: { code: 2000100, name: "2.0.1" } }, modules: [{ apiVersion: { compatible: 12, target: 14 } }] },
      packages: [{ name: "feature-default", moduleType: "feature" }, { name: "entry-default", moduleType: "entry" }]
    };
    const info = await inspect(zipOf({ "pack.info": JSON.stringify(pack), "feature-default.hap": hap("功能", "x86_64"), "entry-default.hap": hap("入口", "arm64-v8a") }), "demo.app");
    assert.deepEqual(pick(info, "kind", "platform", "packageName", "versionName", "versionCode", "appName", "minSdk", "targetSdk", "minOsLabel"), ["hap", "harmony", "com.example.hap", "2.0.1", 2000100, "入口", 12, 14, "HarmonyOS API 12"]);
    assert.deepEqual(info.nativeAbis, ["arm64-v8a", "x86_64"]);
  });

  it("wgt 读 manifest.json，普通压缩包仍按文件名识别", async () => {
    const info = await inspect(zipOf({ "manifest.json": '{"id":"__UNI__ABCDEF","name":"Demo","version":{"name":"1.2.3","code":"123"}}' }), "demo.wgt");
    assert.deepEqual(pick(info, "kind", "platform", "packageName", "appName", "versionName", "versionCode"), ["wgt", "all", "__UNI__ABCDEF", "Demo", "1.2.3", 123]);
    const zip = await inspect(zipOf({ "index.html": "x" }), "site-3.2.1.zip");
    assert.deepEqual(pick(zip, "kind", "platform", "versionName"), ["unknown", "all", "3.2.1"]);
    const tar = await inspect("x", "site-3.2.1.tar.gz");
    assert.deepEqual(pick(tar, "kind", "platform", "versionName"), ["unknown", "all", "3.2.1"]);
  });
});

// ── 苹果平台 ──

const plistXml = (doc) => `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>${Object.entries(doc).map(([k, v]) => `<key>${k}</key><string>${v}</string>`).join("\n")}</dict></plist>`;

const PNG_HEAD = Buffer.from("\x89PNG\r\n\x1a\n", "latin1");
const pngChunk = (kind, body) => Buffer.concat([be32(body.length), Buffer.from(kind), body, be32(0)]);

/** 2×2、BGRA 预乘、裸 deflate，第二行用 Up 过滤：红、半透明绿 / 蓝、全透明 */
function cgbiPng() {
  const first = [0, 0, 255, 255, 0, 64, 0, 128];
  const second = [255, 0, 0, 255, 0, 0, 0, 0];
  const raw = Buffer.from([0, ...first, 2, ...second.map((v, i) => (v - first[i]) & 0xff)]);
  return Buffer.concat([
    PNG_HEAD,
    pngChunk("CgBI", Buffer.from([0x50, 0, 0x20, 2])),
    pngChunk("IHDR", Buffer.from([0, 0, 0, 2, 0, 0, 0, 2, 8, 6, 0, 0, 0])),
    pngChunk("IDAT", deflateRawSync(raw)),
    pngChunk("IEND", Buffer.alloc(0))
  ]);
}

function xarOf(files) {
  let heap = Buffer.alloc(0);
  let toc = '<?xml version="1.0" encoding="UTF-8"?><xar><toc>';
  for (const [path, content] of files) {
    const body = deflateSync(content);
    const [dir, name] = path.includes("/") ? path.split("/") : ["", path];
    if (dir) toc += `<file><name>${dir}</name><type>directory</type>`;
    toc += `<file><data><offset>${heap.length}</offset><size>${content.length}</size><length>${body.length}</length><encoding style="application/x-gzip"/></data><name>${name}</name><type>file</type></file>`;
    if (dir) toc += "</file>";
    heap = Buffer.concat([heap, body]);
  }
  toc += "</toc></xar>";
  const packed = deflateSync(toc);
  return Buffer.concat([Buffer.from("xar!"), Buffer.from([0, 28, 0, 1]), be64(packed.length), be64(toc.length), be32(1), packed, heap]);
}

const packageInfo =
  '<pkg-info identifier="com.example.mac.pkg" version="1.4.2" install-location="/Applications"><payload installKBytes="2048" numberOfFiles="3"/><bundle path="./Demo.app" id="com.example.mac" CFBundleShortVersionString="1.4.2" CFBundleVersion="42"/></pkg-info>';

describe("苹果平台", () => {
  const doc = plistXml({ CFBundleIdentifier: "com.example.ios", CFBundleDisplayName: "Demo", CFBundleShortVersionString: "3.1.0", CFBundleVersion: "310", MinimumOSVersion: "15.0" });

  it("IPA 的 CgBI 图标还原成普通 PNG", async () => {
    const info = await inspect(zipOf({ "Payload/Demo.app/Info.plist": doc, "Payload/Demo.app/AppIcon60x60@2x.png": cgbiPng() }), "demo.ipa");
    assert.deepEqual(pick(info, "kind", "packageName", "versionName", "versionCode", "buildNumber", "minOsLabel"), ["ipa", "com.example.ios", "3.1.0", 310, "310", "iOS 15.0"]);
    const png = await iconBytes(info);
    const chunks = {};
    for (let p = 8; p < png.length; ) {
      const length = png.readUInt32BE(p);
      const kind = png.toString("latin1", p + 4, p + 8);
      chunks[kind] = png.subarray(p + 8, p + 8 + length);
      assert.equal(png.readUInt32BE(p + 8 + length), crc32(png.subarray(p + 4, p + 8 + length)), `${kind} 的 CRC`);
      p += 12 + length;
    }
    assert.deepEqual(Object.keys(chunks), ["IHDR", "IDAT", "IEND"]);
    assert.deepEqual([...inflateSync(chunks.IDAT)], [0, 255, 0, 0, 255, 0, 128, 0, 128, 0, 0, 0, 255, 255, 0, 0, 0, 0]);
  });

  it("图标损坏时静默跳过", async () => {
    const info = await inspect(zipOf({ "Payload/Demo.app/Info.plist": doc, "Payload/Demo.app/AppIcon60x60@2x.png": cgbiPng().subarray(0, 60) }), "demo.ipa");
    assert.deepEqual(pick(info, "icon", "warnings"), [undefined, []]);
  });

  it("zip 里的 .app", async () => {
    const icon = Buffer.concat([PNG_HEAD, Buffer.from("icon")]);
    const cpu = (type) => Buffer.concat([be32(type), Buffer.alloc(16)]);
    const info = await inspect(
      zipOf({
        "Demo.app/Contents/Frameworks/Helper.app/Contents/Info.plist": "not a plist",
        "__MACOSX/Demo.app/Contents/Info.plist": "x",
        "Demo.app/Contents/Info.plist": plistXml({ CFBundleIdentifier: "com.example.mac", CFBundleName: "Demo &amp; Co", CFBundleShortVersionString: "1.4.2", CFBundleVersion: "42", LSMinimumSystemVersion: "11.0", CFBundleExecutable: "Demo", CFBundleIconFile: "AppIcon" }),
        "Demo.app/Contents/MacOS/Demo": Buffer.concat([be32(0xcafebabe), be32(2), cpu(0x01000007), cpu(0x0100000c), Buffer.alloc(100_000, 7)]),
        "Demo.app/Contents/Resources/AppIcon.icns": Buffer.concat([Buffer.from("icns"), be32(16 + icon.length), Buffer.from("ic08"), be32(8 + icon.length), icon])
      }),
      "Demo-mac.zip"
    );
    assert.deepEqual(pick(info, "kind", "platform", "packageName", "appName", "versionName", "versionCode", "buildNumber", "minOsLabel", "abi", "warnings"), ["desktop", "macos", "com.example.mac", "Demo & Co", "1.4.2", 42, "42", "macOS 11.0", "universal", []]);
    assert.deepEqual(info.nativeAbis, ["x64", "arm64"]);
    assert.deepEqual(await iconBytes(info), icon);
  });

  it("pkg 组件包与产品包", async () => {
    const component = await inspect(xarOf([["PackageInfo", packageInfo]]), "demo.pkg");
    assert.deepEqual(pick(component, "platform", "packageName", "versionName", "versionCode", "installedSize"), ["macos", "com.example.mac.pkg", "1.4.2", 42, 2097152]);
    const distribution =
      '<?xml version="1.0"?><installer-gui-script minSpecVersion="2"><title>Demo</title><product id="com.example.mac" version="1.5.0"/><options hostArchitectures="arm64"/><volume-check><allowed-os-versions><os-version min="12.0"/></allowed-os-versions></volume-check><pkg-ref id="com.example.mac.pkg" version="1.4.2">#demo.pkg</pkg-ref></installer-gui-script>';
    const product = await inspect(
      xarOf([
        ["Distribution", distribution],
        ["helper.pkg/PackageInfo", '<pkg-info identifier="com.example.helper" version="9"><payload installKBytes="1"/></pkg-info>'],
        ["demo.pkg/PackageInfo", packageInfo]
      ]),
      "demo.pkg"
    );
    assert.deepEqual(pick(product, "packageName", "appName", "versionName", "versionCode", "abi", "minOsLabel"), ["com.example.mac", "Demo", "1.5.0", 42, "arm64", "macOS 12.0"]);
  });

  it("dmg 核对 koly 尾部，版本取自文件名", async () => {
    const info = await inspect(Buffer.concat([Buffer.alloc(512), padded(Buffer.from("koly"), 512)]), "Demo-2.0.0-arm64.dmg");
    assert.deepEqual(pick(info, "platform", "versionName", "abi"), ["macos", "2.0.0", "arm64"]);
    assert.ok(info.warnings.some((w) => w.includes("取自文件名")));
    assert.ok((await inspect("x", "Demo-2.0.0.dmg")).warnings.some((w) => w.includes("koly")));
  });
});

// ── Windows ──

const MSI_ALPHABET = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz._";

function msiName(name) {
  if (name.startsWith("\x05")) return [...name].map((c) => c.charCodeAt(0));
  const out = [0x4840];
  for (let i = 0; i < name.length; i += 2) {
    const low = MSI_ALPHABET.indexOf(name[i]);
    out.push(i + 1 < name.length ? 0x3800 + low + MSI_ALPHABET.indexOf(name[i + 1]) * 64 : 0x4800 + low);
  }
  return out;
}

/** 512 字节扇区的复合文档；不足 4096 字节的流进迷你流，其余直接占扇区 */
function cfbOf(streams) {
  const END = 0xfffffffe;
  const sectors = [];
  const fat = [];
  const miniFat = [];
  let mini = Buffer.alloc(0);
  const add = (bytes) => {
    const start = fat.length;
    const body = padded(bytes, 512);
    sectors.push(body);
    for (let i = 0; i < body.length / 512; i++) fat.push(start + i + 1);
    fat[fat.length - 1] = END;
    return start;
  };
  const entry = (units, type, start, size) => {
    const e = Buffer.alloc(128);
    units.forEach((u, i) => e.writeUInt16LE(u, i * 2));
    e.writeUInt16LE(units.length * 2 + 2, 64);
    e[66] = type;
    e.fill(0xff, 68, 80); // 左、右兄弟与子节点，默认没有
    e.writeUInt32LE(start, 116);
    e.writeUInt32LE(size, 120);
    return e;
  };
  const entries = Object.entries(streams).map(([name, body]) => {
    let start;
    if (body.length >= 4096) start = add(body);
    else {
      start = miniFat.length;
      mini = padded(Buffer.concat([mini, body]), 64);
      while (miniFat.length < mini.length / 64) miniFat.push(miniFat.length + 1);
      miniFat[miniFat.length - 1] = END;
    }
    return entry(msiName(name), 2, start, body.length);
  });
  // 末尾是一个子存储（多语言安装包内嵌的语言转换），里面的同名流不该被读到
  const sub = entry([...Buffer.from("1028")], 1, 0, 0);
  sub.writeUInt32LE(entries.length + 2, 76);
  entries.forEach((e, i) => e.writeUInt32LE(i + 2, 72));
  entries.push(sub, entry(msiName("Property"), 2, 0, 6));
  const root = entry(msiName("\x05Root").slice(1), 5, add(mini), mini.length);
  root.writeUInt32LE(1, 76);
  const dirStart = add(Buffer.concat([root, ...entries]));
  const miniFatStart = add(padded(Buffer.concat(miniFat.map(u32)), 512, 0xff));
  const fatStart = fat.length;
  let fatSectors = 1;
  while ((fat.length + fatSectors) * 4 > fatSectors * 512) fatSectors++;
  for (let i = 0; i < fatSectors; i++) fat.push(0xfffffffd);
  const header = Buffer.alloc(512);
  Buffer.from("d0cf11e0a1b11ae1", "hex").copy(header);
  header.writeUInt16LE(9, 30);
  header.writeUInt16LE(6, 32);
  header.writeUInt32LE(fatSectors, 44);
  header.writeUInt32LE(dirStart, 48);
  header.writeUInt32LE(4096, 56);
  header.writeUInt32LE(miniFatStart, 60);
  header.writeUInt32LE(1, 64);
  header.writeUInt32LE(END, 68);
  header.fill(0xff, 76);
  for (let i = 0; i < fatSectors; i++) header.writeUInt32LE(fatStart + i, 76 + i * 4);
  return Buffer.concat([header, ...sectors, padded(Buffer.concat(fat.map(u32)), 512, 0xff)]);
}

function msiOf(refSize, codepage, props) {
  const pool = [u16(codepage), u16(refSize === 3 ? 0x8000 : 0)];
  const data = [];
  let id = 0;
  const intern = (value) => {
    const bytes = Buffer.from(value);
    if (bytes.length > 0xffff) pool.push(u16(0), u16(1), u16(bytes.length & 0xffff), u16(bytes.length >> 16));
    else pool.push(u16(bytes.length), u16(1));
    data.push(bytes);
    return u32(++id).subarray(0, refSize);
  };
  const refs = props.map(([key, value]) => [intern(key), intern(value)]);
  // 摘要信息：头部 28 字节 + 属性集标识 16 字节 + 偏移 4 字节，Template 是第 7 项
  const template = Buffer.from("x64;1033\0\0\0\0");
  const summary = Buffer.concat([Buffer.alloc(44), u32(48), u32(24 + template.length), u32(1), u32(7), u32(16), u32(0x1e), u32(9), template]);
  return cfbOf({
    "\x05SummaryInformation": summary,
    Property: Buffer.concat([...refs.map((r) => r[0]), ...refs.map((r) => r[1])]),
    _StringPool: Buffer.concat(pool),
    _StringData: Buffer.concat(data)
  });
}

const appxManifest =
  '<?xml version="1.0" encoding="utf-8"?><Package xmlns="http://schemas.microsoft.com/appx/manifest/foundation/windows10" xmlns:uap="http://schemas.microsoft.com/appx/manifest/uap/windows10"><Identity Name="Aegis.Demo" Publisher="CN=Aegis" Version="1.4.2.0" ProcessorArchitecture="x64"/><Properties><DisplayName>Demo</DisplayName><PublisherDisplayName>Aegis &amp; Co</PublisherDisplayName><Logo>Assets\\StoreLogo.png</Logo></Properties><Dependencies><TargetDeviceFamily Name="Windows.Desktop" MinVersion="10.0.17763.0" MaxVersionTested="10.0.22621.0"/></Dependencies><Applications><Application Id="App"><uap:VisualElements DisplayName="Demo" Square150x150Logo="Assets\\Square150x150Logo.png"/></Application></Applications></Package>';

describe("Windows", () => {
  for (const refSize of [2, 3]) {
    it(`MSI 读 Property 表（${refSize} 字节引用）`, async () => {
      const bytes = msiOf(refSize, 936, [
        ["Comments", "a".repeat(70000)], // 超过 64 KB 的字符串在池里占两项
        ["ProductName", Buffer.from([0xd1, 0xdd, 0xca, 0xbe])],
        ["ProductVersion", "1.4.2"],
        ["Manufacturer", "Aegis"],
        ["ProductCode", "{11111111-2222-3333-4444-555555555555}"],
        ["VersionCode", "1040299"]
      ]);
      const info = await inspect(bytes, "setup.msi");
      assert.deepEqual(pick(info, "warnings", "kind", "platform", "appName", "versionName", "versionCode", "publisher", "productCode", "abi"), [[], "desktop", "windows", "演示", "1.4.2", 1040299, "Aegis", "{11111111-2222-3333-4444-555555555555}", "x64"]);
    });
  }

  it("坏的 MSI 回退到文件名", async () => {
    const info = await inspect("x", "setup-1.0.0.msi");
    assert.equal(info.versionName, "1.0.0");
    assert.ok(info.warnings.some((w) => w.includes("不是有效的 MSI")));
  });

  const msix = zipOf({ "AppxManifest.xml": appxManifest, "Assets/Square150x150Logo.scale-200.png": "normal", "Assets/Square150x150Logo.scale-200_contrast-black.png": "high contrast" }, { stored: true });

  it("MSIX 读清单与图标", async () => {
    const info = await inspect(msix, "demo.msix");
    assert.deepEqual(pick(info, "platform", "packageName", "appName", "versionName", "abi", "publisher", "minOsLabel"), ["windows", "Aegis.Demo", "Demo", "1.4.2", "x64", "Aegis & Co", "Windows 10（10.0.17763）"]);
    assert.equal(String(await iconBytes(info)), "normal");
  });

  it("msixbundle 合并各应用包的架构", async () => {
    const manifest =
      '<Bundle><Identity Name="Aegis.Demo" Publisher="CN=Aegis" Version="1.5.0.0"/><Packages><Package Type="resource" Version="1.4.2.0" FileName="lang.msix"/><Package Type="application" Version="1.4.2.0" Architecture="x64" FileName="demo_x64.msix"/><Package Type="application" Version="1.4.2.0" Architecture="arm64" FileName="demo_arm64.msix"/></Packages></Bundle>';
    const info = await inspect(zipOf({ "AppxMetadata/AppxBundleManifest.xml": manifest, "demo_x64.msix": msix }, { stored: true }), "demo.msixbundle");
    assert.deepEqual(pick(info, "packageName", "appName", "versionName", "abi", "publisher"), ["Aegis.Demo", "Demo", "1.5.0", "universal", "Aegis & Co"]);
    assert.deepEqual(info.nativeAbis, ["x64", "arm64"]);
    assert.equal(info.warnings.length, 1);
    assert.ok(info.icon);
  });
});

// ── Linux ──

const debControl = "Package: voyage\nVersion: 1:1.4.2+42\nArchitecture: amd64\nMaintainer: Aegis Team <dev@example.com>\nInstalled-Size: 2048\nDescription: demo\n Package: not-a-field\n";
// python lzma.compress(control.tar, preset=9) 的输出，内容即 debControl；与 formats_test.go 是同一份
const debControlXz =
  "/Td6WFoAAATm1rRGAgAhARwAAAAQz1jM4Cf/AONdABcLyOfZ5dHD1ZV9QtvcDlxs1FkS8hVsSdcwjmE+JgaKnUj6ffpwB+FcNS4Kmd+QfzsEJmOtihPWLQIw0XDlyHub/PpY82JpIdrakzKvHLnKf0qgkTzAqt8tZTF0gipFV6NMOc7aPimjkcuKRABDF6aeM7JEmx3uCp4sRTXghnmS2MSWBMMUF2XhaMRtLFqgGFyO3jyJCncp86TCgNnHRkuWiQ/kMS2xU0yf1sH4YaAaj2fTIYneOqrt3L/qFZkumR8blXj6sDF3IfBx8gUtZX9BZWAtLJiurCt4Nh+05Q6/lUAAAACPKWsinU1HNgAB/wGAUAAAKs4Um7HEZ/sCAAAAAARZWg==";

const tarOf = (name, body) => {
  const header = Buffer.alloc(512);
  header.write(name, 0);
  header.write(body.length.toString(8).padStart(11, "0"), 124);
  return Buffer.concat([header, padded(Buffer.from(body), 512), Buffer.alloc(1024)]);
};

const debOf = (suffix, control) =>
  Buffer.concat([
    Buffer.from("!<arch>\n"),
    ...[["debian-binary", Buffer.from("2.0\n")], ["_odd", Buffer.from("abc")], [`control.tar${suffix}`, control], ["data.tar", Buffer.alloc(0)]].flatMap(([name, body]) => [
      Buffer.from(`${name.padEnd(16)}${"0".padEnd(12)}${"0".padEnd(6)}${"0".padEnd(6)}${"100644".padEnd(8)}${String(body.length).padEnd(10)}\`\n`),
      padded(body, 2, 10)
    ])
  ]);

function rpmHeader(tags) {
  const index = [];
  let store = Buffer.alloc(0);
  for (const [tag, value] of tags) {
    const isText = typeof value === "string";
    if (!isText) store = padded(store, 4);
    index.push(be32(tag), be32(isText ? 6 : 4), be32(store.length), be32(1));
    store = Buffer.concat([store, isText ? Buffer.from(`${value}\0`) : be32(value)]);
  }
  return Buffer.concat([be32(0x8eade801), be32(0), be32(tags.length), be32(store.length), ...index, store]);
}

const rpm = Buffer.concat([
  padded(Buffer.concat([padded(be32(0xedabeedb), 96), rpmHeader([[1000, "sig"]])]), 8),
  rpmHeader([[1000, "voyage"], [1001, "1.4.2"], [1002, "42.fc40"], [1009, 4096], [1011, "Aegis"], [1022, "aarch64"]])
]);

describe("Linux", () => {
  const tar = tarOf("./control", debControl);
  const expected = ["linux", "voyage", "1.4.2", 42, "x64", "Aegis Team", 2097152];
  const fields = ["platform", "packageName", "versionName", "versionCode", "abi", "publisher", "installedSize"];
  for (const [suffix, control] of Object.entries({ "": tar, ".gz": gzipSync(tar), ".xz": Buffer.from(debControlXz, "base64") })) {
    it(`deb：control.tar${suffix}`, async () => assert.deepEqual(pick(await inspect(debOf(suffix, control), "voyage.deb"), ...fields), expected));
  }

  it("deb：zstd 取决于运行环境，不支持时提醒并回退到文件名", async () => {
    const info = await inspect(debOf(".zst", zstdCompressSync(tar)), "voyage-1.0.0.deb");
    if (info.packageName) assert.deepEqual(pick(info, ...fields), expected);
    else {
      assert.equal(info.versionName, "1.0.0");
      assert.ok(info.warnings.some((w) => w.includes("zstd")));
    }
  });

  it("xz：超过上限与截断都报错", () => {
    const data = Buffer.from(debControlXz, "base64");
    assert.equal(decodeXz(data, 1 << 20).length, 10240);
    assert.throws(() => decodeXz(data, 1000));
    for (let n = 0; n < data.length - 40; n++) assert.throws(() => decodeXz(data.subarray(0, n), 1 << 20));
  });

  it("rpm", async () => {
    const info = await inspect(rpm, "voyage.rpm");
    assert.deepEqual(pick(info, "platform", "packageName", "versionName", "buildNumber", "abi", "publisher", "installedSize"), ["linux", "voyage", "1.4.2", "42.fc40", "arm64", "Aegis", 4096]);
  });

  it("AppImage", async () => {
    const head = Buffer.alloc(64);
    head.write("\x7fELF\x02\x01\x01\x00AI\x02", "latin1");
    head[18] = 0xb7;
    assert.deepEqual(pick(await inspect(head, "Demo-1.4.2.AppImage"), "platform", "versionName", "abi"), ["linux", "1.4.2", "arm64"]);
  });
});

describe("异常输入", () => {
  it("截断与改写后的文件只产生提醒或中文错误", async () => {
    const samples = { "a.aab": aab, "a.rpm": rpm, "a.deb": debOf(".xz", Buffer.from(debControlXz, "base64")), "a.pkg": xarOf([["PackageInfo", packageInfo]]), "a.msi": msiOf(2, 0, [["ProductName", "Demo"], ["ProductVersion", "1.0.0"]]) };
    let seed = 1;
    const random = (n) => (seed = (seed * 48271) % 0x7fffffff) % n;
    for (const [name, bytes] of Object.entries(samples)) {
      for (let i = 0; i < 60; i++) {
        let mutated = Buffer.from(bytes);
        if (i % 3 === 0) mutated = mutated.subarray(0, random(mutated.length));
        else for (let k = 0; k <= random(6); k++) mutated[random(mutated.length)] = random(256);
        try {
          const info = await inspect(mutated, name);
          assert.ok(Array.isArray(info.nativeAbis));
        } catch (error) {
          assert.match(error.message, /不是有效的安装包|损坏|过大|不支持/, `${name} 第 ${i} 次改写：${error.stack}`);
        }
      }
    }
  });

  it("XML 解析：注释、CDATA、实体、引号里的 >", () => {
    const root = parseXml(`<?xml version="1.0"?><!-- <x> --><a:r k='1>2' n:v="&lt;&#x4e2d;&#20013;&unknown;"><![CDATA[<raw>&amp;]]><b/>&amp;t</a:r>`);
    assert.deepEqual(root, { name: "r", attrs: { k: "1>2", v: "<中中&unknown;" }, children: [{ name: "b", attrs: {}, children: [], text: "" }], text: "<raw>&amp;&t" });
    assert.equal(parseXml("<a>".repeat(1000)), null);
    assert.equal(parseXml("not xml"), null);
  });
});
