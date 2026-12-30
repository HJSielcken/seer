// What the page may ask, and the texts of the first page out of core/strings.
const COMMANDS: &[&str] = &["start", "find", "open", "other_address", "load", "set", "stop", "full_screen"];

fn main() {
    println!("cargo:rustc-link-lib=mpv");
    let file = "../core/strings/en.json";
    println!("cargo:rerun-if-changed={file}");
    let all: serde_json::Value = serde_json::from_str(&std::fs::read_to_string(file).expect(file)).expect(file);
    let words: serde_json::Map<_, _> = ["address", "addressHint", "connect", "connecting", "notSeer", "otherAddress"]
        .map(|k| (k.to_owned(), all["signIn"][k].clone()))
        .into_iter()
        .inspect(|(k, v)| assert!(v.is_string(), "signIn.{k} is not in {file}"))
        .collect();
    let out = std::path::Path::new(&std::env::var("OUT_DIR").unwrap()).join("words.json");
    std::fs::write(out, serde_json::to_string(&words).unwrap()).unwrap();
    tauri_build::try_build(tauri_build::Attributes::new().app_manifest(tauri_build::AppManifest::new().commands(COMMANDS))).unwrap();
}
