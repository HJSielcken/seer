#!/usr/bin/env python3
"""Read-only inventory of an *arr media stack (Sonarr, Radarr, Prowlarr,
Bazarr, Jellyseerr, qBittorrent, Jellyfin) for designing a replacement.

It never writes anything except to stdout, opens SQLite databases in
read-only mode, and redacts anything that looks like a secret.

Usage:  python3 inspect-stack.py ROOT [ROOT ...] > stack-report.md
        e.g. python3 inspect-stack.py /volume1/docker /volume2/docker_data

Pass every folder that holds compose files or app config: the app config is
often mounted from somewhere else than the compose file.
"""
import json
import os
import re
import sqlite3
import sys

ROOTS = [os.path.abspath(r) for r in sys.argv[1:]] or ["/volume1/docker"]
ROOT = os.path.commonpath(ROOTS) if len(ROOTS) > 1 else ROOTS[0]
MAX_DEPTH = 5
SECRET = re.compile(
    r"(api[_-]?key|apikey|pass(word|key|wd)?|secret|token|cookie|rss[_-]?key|"
    r"salt|hash|credential|auth|private|username|user(name)?$|email|mail[_-]?(from|to)|"
    r"webhook|chat[_-]?id|\bsid\b)",
    re.I,
)
EMAIL = re.compile(r"[\w.+-]+@[\w-]+(\.[\w-]+)+")
SKIP_DIRS = {"cache", "Cache", "logs", "log", "MediaCover", "metadata", "Backups",
             "backups", "transcodes", "node_modules", ".git", "@eaDir", "#recycle"}


def out(s=""):
    print(s)


def redact_value(key, val):
    if SECRET.search(str(key)):
        return "<redacted>"
    if isinstance(val, str):
        val = EMAIL.sub("<redacted-email>", val)
        # strip passkeys / tokens embedded in URLs
        val = re.sub(r"([?&](apikey|passkey|key|token|uid|pass)=)[^&\s]+", r"\1<redacted>", val, flags=re.I)
        val = re.sub(r"//[^/@\s]+:[^/@\s]+@", "//<redacted>@", val)
    return val


def redact(obj):
    if isinstance(obj, dict):
        return {k: ("<redacted>" if SECRET.search(str(k)) else redact(redact_value(k, v)))
                for k, v in obj.items()}
    if isinstance(obj, list):
        return [redact(x) for x in obj]
    return obj


def walk(root):
    root_depth = root.rstrip("/").count("/")
    for d, dirs, files in os.walk(root):
        dirs[:] = [x for x in dirs if x not in SKIP_DIRS]
        if d.count("/") - root_depth >= MAX_DEPTH:
            dirs[:] = []
        for f in files:
            yield os.path.join(d, f)


def rel(p):
    return os.path.relpath(p, ROOT)


FILES = [f for r in ROOTS for f in walk(r)]


def find(names):
    names = {n.lower() for n in names}
    return [p for p in FILES if os.path.basename(p).lower() in names]


def ro(path):
    con = sqlite3.connect(f"file:{path}?mode=ro&immutable=1", uri=True)
    con.row_factory = sqlite3.Row
    return con


def q(con, sql):
    try:
        return [dict(r) for r in con.execute(sql).fetchall()]
    except Exception as e:  # table may not exist in this version
        return [{"error": str(e)}]


def jl(v):
    try:
        return json.loads(v) if isinstance(v, str) else v
    except Exception:
        return v


def table(rows, cols=None):
    if not rows:
        out("_none_\n")
        return
    cols = cols or list(rows[0].keys())
    out("| " + " | ".join(cols) + " |")
    out("|" + "---|" * len(cols))
    for r in rows:
        cells = []
        for c in cols:
            v = r.get(c, "")
            if isinstance(v, (dict, list)):
                v = json.dumps(v, separators=(",", ":"))
            cells.append(str(v).replace("|", "\\|").replace("\n", " ")[:400])
        out("| " + " | ".join(cells) + " |")
    out()


def settings_summary(s, keep=None):
    s = jl(s)
    if not isinstance(s, dict):
        return s
    s = redact(s)
    if keep:
        s = {k: v for k, v in s.items() if k in keep}
    return s


# ---------------------------------------------------------------- compose
def section_compose():
    out("## Compose files\n")
    for p in find(["docker-compose.yml", "docker-compose.yaml", "compose.yml", "compose.yaml"]):
        out(f"### {rel(p)}\n```yaml")
        try:
            for line in open(p, encoding="utf-8", errors="replace"):
                line = line.rstrip("\n")
                # also matches commented-out lines ("# - ADMIN_PASSWORD=...")
                m = re.match(r"^(\s*(?:#\s*)?-?\s*[\"']?)([A-Za-z0-9_.\-]+)([\"']?\s*[:=]\s*)(.+)$", line)
                if m and SECRET.search(m.group(2)):
                    line = f"{m.group(1)}{m.group(2)}{m.group(3)}<redacted>"
                out(redact_value("", line))
        except Exception as e:
            out(f"# could not read: {e}")
        out("```\n")
    envs = [rel(p) for p in FILES if os.path.basename(p) == ".env"]
    out(f".env files present (not read): {envs}\n")


# ---------------------------------------------------------------- sonarr/radarr
def section_arr(dbname, label):
    for db in find([dbname]):
        out(f"## {label} ({rel(db)})\n")
        con = ro(db)
        quals = {}
        for r in q(con, "SELECT * FROM QualityDefinitions"):
            if "Quality" in r:
                quals[r["Quality"]] = r.get("Title")
        cf = {r["Id"]: r["Name"] for r in q(con, "SELECT Id, Name FROM CustomFormats") if "Id" in r}

        def qname(item):
            if item.get("quality") is not None:
                return quals.get(item["quality"], str(item["quality"]))
            return item.get("name") or "group"

        out("### Quality profiles\n")
        rows = []
        for r in q(con, "SELECT * FROM QualityProfiles"):
            if "error" in r:
                rows.append(r)
                continue
            items = jl(r.get("Items")) or []
            allowed = []
            for it in items:
                if it.get("allowed"):
                    if it.get("items"):
                        allowed.append(f"{it.get('name')}[" + ",".join(qname(i) for i in it["items"]) + "]")
                    else:
                        allowed.append(qname(it))
            scores = [f"{cf.get(f.get('format'), f.get('format'))}={f.get('score')}"
                      for f in (jl(r.get("FormatItems")) or []) if f.get("score")]
            rows.append({"Name": r.get("Name"),
                         "Cutoff": quals.get(r.get("Cutoff"), r.get("Cutoff")),
                         "Upgrade": r.get("UpgradeAllowed"),
                         "MinFormatScore": r.get("MinFormatScore"),
                         "CutoffFormatScore": r.get("CutoffFormatScore"),
                         "Allowed": ", ".join(allowed),
                         "CF scores": ", ".join(scores),
                         "Language": r.get("Language", "")})
        table(rows)

        out("### Custom formats\n")
        rows = []
        for r in q(con, "SELECT * FROM CustomFormats"):
            specs = jl(r.get("Specifications")) or []
            rows.append({"Name": r.get("Name"),
                         "Specs": "; ".join(f"{s.get('name') or s.get('implementation')}"
                                            f"({s.get('implementation', '')}{' NOT' if s.get('negate') else ''}"
                                            f"{' REQ' if s.get('required') else ''})"
                                            for s in specs if isinstance(s, dict))})
        table(rows)

        out("### Release profiles / delay profiles\n")
        table(q(con, "SELECT * FROM ReleaseProfiles"))
        table(q(con, "SELECT * FROM DelayProfiles"))

        out("### Root folders\n")
        table(q(con, "SELECT Path FROM RootFolders"))

        out("### Naming\n")
        table(q(con, "SELECT * FROM NamingConfig"))

        out("### Config (non-secret)\n")
        table([r for r in q(con, "SELECT Key, Value FROM Config")
               if "error" in r or not SECRET.search(r.get("Key", ""))])

        out("### Download clients\n")
        table([{"Name": r.get("Name"), "Impl": r.get("Implementation"), "Enable": r.get("Enable"),
                "Priority": r.get("Priority"),
                "Settings": settings_summary(r.get("Settings"),
                                             {"host", "port", "useSsl", "urlBase", "tvCategory", "movieCategory",
                                              "category", "recentTvPriority", "initialState", "sequentialOrder",
                                              "firstAndLast", "contentLayout"})}
               for r in q(con, "SELECT * FROM DownloadClients")])
        table(q(con, "SELECT * FROM RemotePathMappings"))

        out("### Indexers (as synced)\n")
        table([{"Name": r.get("Name"), "Impl": r.get("Implementation"), "Rss": r.get("EnableRss"),
                "AutoSearch": r.get("EnableAutomaticSearch"), "Priority": r.get("Priority"),
                "Settings": settings_summary(r.get("Settings"),
                                             {"categories", "animeCategories", "minimumSeeders", "seedCriteria"})}
               for r in q(con, "SELECT * FROM Indexers")])

        out("### Notifications / connections\n")
        table([{"Name": r.get("Name"), "Impl": r.get("Implementation"),
                "OnGrab": r.get("OnGrab"), "OnDownload": r.get("OnDownload"), "OnUpgrade": r.get("OnUpgrade"),
                "Settings": settings_summary(r.get("Settings"), {"host", "port", "useSsl", "updateLibrary",
                                                                 "mapFrom", "mapTo"})}
               for r in q(con, "SELECT * FROM Notifications")])

        out("### Import lists\n")
        table([{"Name": r.get("Name"), "Impl": r.get("Implementation"), "Enable": r.get("EnableAuto") or r.get("Enabled"),
                "RootFolder": r.get("RootFolderPath")} for r in q(con, "SELECT * FROM ImportLists")])

        out("### Tags\n")
        table(q(con, "SELECT Id, Label FROM Tags"))

        out("### Counts\n")
        for t in ("Series", "Movies", "Episodes", "EpisodeFiles", "MovieFiles", "History", "Blocklist"):
            r = q(con, f"SELECT COUNT(*) AS n FROM {t}")
            if "error" not in r[0]:
                out(f"- {t}: {r[0]['n']}")
        for t, col in (("Series", "Monitored"), ("Movies", "Monitored")):
            r = q(con, f"SELECT {col} AS m, COUNT(*) AS n FROM {t} GROUP BY {col}")
            if r and "error" not in r[0]:
                out(f"- {t} monitored breakdown: " + ", ".join(f"{x['m']}={x['n']}" for x in r))
        r = q(con, "SELECT SeriesType AS t, COUNT(*) AS n FROM Series GROUP BY SeriesType")
        if r and "error" not in r[0]:
            out("- Series types (0=standard,1=daily,2=anime): " + ", ".join(f"{x['t']}={x['n']}" for x in r))
        out()
        con.close()


# ---------------------------------------------------------------- prowlarr
def section_prowlarr():
    for db in find(["prowlarr.db"]):
        out(f"## Prowlarr ({rel(db)})\n")
        con = ro(db)
        out("### Indexers\n")
        table([{"Name": r.get("Name"), "Impl": r.get("Implementation"), "Contract": r.get("ConfigContract"),
                "Enable": r.get("Enable"), "Priority": r.get("Priority"), "Tags": r.get("Tags"),
                "AppProfile": r.get("AppProfileId"),
                "Settings": settings_summary(r.get("Settings"), {"definitionFile", "baseUrl", "baseSettings"})}
               for r in q(con, "SELECT * FROM Indexers")])
        out("### Indexer proxies\n")
        table([{"Name": r.get("Name"), "Impl": r.get("Implementation"), "Tags": r.get("Tags")}
               for r in q(con, "SELECT * FROM IndexerProxies")])
        out("### Applications\n")
        table([{"Name": r.get("Name"), "Impl": r.get("Implementation"), "SyncLevel": r.get("SyncLevel"),
                "Settings": settings_summary(r.get("Settings"), {"prowlarrUrl", "baseUrl", "syncCategories"})}
               for r in q(con, "SELECT * FROM Applications")])
        out("### App sync profiles\n")
        table(q(con, "SELECT * FROM AppSyncProfiles"))
        out("### Download clients\n")
        table([{"Name": r.get("Name"), "Impl": r.get("Implementation")} for r in q(con, "SELECT * FROM DownloadClients")])
        out("### Tags\n")
        table(q(con, "SELECT Id, Label FROM Tags"))
        out("### Indexer status (failures)\n")
        table(q(con, "SELECT i.Name, s.EscalationLevel, s.DisabledTill, s.MostRecentFailure "
                     "FROM IndexerStatus s JOIN Indexers i ON i.Id = s.ProviderId"))
        con.close()


# ---------------------------------------------------------------- bazarr
def section_bazarr():
    for db in find(["bazarr.db"]):
        out(f"## Bazarr ({rel(db)})\n")
        con = ro(db)
        out("### Enabled languages\n")
        table(q(con, "SELECT code2, name FROM table_settings_languages WHERE enabled = 1"))
        out("### Language profiles\n")
        table(q(con, "SELECT * FROM table_languages_profiles"))
        out("### Counts\n")
        for t in ("table_shows", "table_episodes", "table_movies", "table_history", "table_history_movie"):
            r = q(con, f"SELECT COUNT(*) AS n FROM {t}")
            if "error" not in r[0]:
                out(f"- {t}: {r[0]['n']}")
        out()
        con.close()
    for cfg in find(["config.yaml"]):
        if "bazarr" not in cfg.lower():
            continue
        out(f"### Bazarr config ({rel(cfg)}) selected keys\n```")
        section = None
        for line in open(cfg, encoding="utf-8", errors="replace"):
            if re.match(r"^\S", line):
                section = line.strip().rstrip(":")
            key = line.strip().split(":")[0]
            if section == "general" and key in (
                    "enabled_providers", "serie_default_profile", "movie_default_profile", "use_sonarr",
                    "use_radarr", "subfolder", "single_language", "upgrade_subs", "days_to_upgrade_subs",
                    "use_embedded_subs", "adaptive_searching", "minimum_score", "minimum_score_movie",
                    "use_postprocessing", "subzero_mods", "embedded_subs_show_desired"):
                out(line.rstrip())
            elif line.startswith("  - ") and section == "general":
                out(line.rstrip())
            elif section in ("subsync", "sonarr", "radarr") and key in (
                    "use_subsync", "use_subsync_threshold", "subsync_threshold", "ip", "port", "base_url",
                    "only_monitored", "series_sync", "movies_sync"):
                out(f"{section}.{line.strip()}")
        out("```\n")


# ---------------------------------------------------------------- jellyseerr
def section_jellyseerr():
    for p in find(["settings.json"]):
        try:
            data = json.load(open(p, encoding="utf-8"))
        except Exception:
            continue
        if not isinstance(data, dict) or not ({"jellyfin", "radarr", "sonarr", "main"} & set(data)):
            continue
        out(f"## Jellyseerr/Overseerr ({rel(p)})\n```json")
        keep = {}
        main = data.get("main", {})
        keep["main"] = {k: main.get(k) for k in (
            "applicationTitle", "defaultPermissions", "defaultQuotas", "localLogin", "newPlexLogin",
            "mediaServerType", "partialRequestsEnabled", "enableSpecialEpisodes", "locale", "region",
            "originalLanguage", "hideAvailable", "streamingRegion") if k in main}
        jf = data.get("jellyfin", {})
        keep["jellyfin"] = {"libraries": [{"name": l.get("name"), "enabled": l.get("enabled"),
                                           "type": l.get("type")} for l in jf.get("libraries", [])],
                            "ip": jf.get("ip"), "port": jf.get("port")}
        for svc in ("radarr", "sonarr"):
            keep[svc] = [{k: s.get(k) for k in (
                "name", "hostname", "port", "is4k", "isDefault", "activeProfileName", "activeDirectory",
                "activeAnimeProfileName", "activeAnimeDirectory", "minimumAvailability", "enableSeasonFolders",
                "syncEnabled", "preventSearch", "tags") if k in s} for s in data.get(svc, [])]
        keep["notifications"] = {k: {"enabled": v.get("enabled")} for k, v in
                                 data.get("notifications", {}).get("agents", {}).items()}
        out(json.dumps(redact(keep), indent=2))
        out("```\n")
    for db in find(["db.sqlite3"]):
        if "seer" not in db.lower():  # seerr, jellyseer(r), overseerr
            continue
        con = ro(db)
        out(f"### Jellyseerr DB counts ({rel(db)})\n")
        for t in ("user", "media_request", "media", "watchlist", "issue"):
            r = q(con, f"SELECT COUNT(*) AS n FROM {t}")
            if "error" not in r[0]:
                out(f"- {t}: {r[0]['n']}")
        r = q(con, "SELECT type, status, COUNT(*) AS n FROM media_request GROUP BY type, status")
        if r and "error" not in r[0]:
            out("- requests by type/status: " + ", ".join(f"{x['type']}/{x['status']}={x['n']}" for x in r))
        out()
        con.close()


# ---------------------------------------------------------------- qbittorrent
def section_qbit():
    for p in find(["qBittorrent.conf"]):
        out(f"## qBittorrent ({rel(p)})\n```")
        for line in open(p, encoding="utf-8", errors="replace"):
            k = line.split("=")[0]
            if re.search(r"(^Session\\|^BitTorrent\\|SavePath|TempPath|Category|Ratio|Seeding|MaxActive|Queue|Interface|"
                         r"Port|Encryption|AutoTMM|TorrentContentLayout|Preallocation|ExcludedFileNames|"
                         r"RSS|Anonymous|DHT|PeX|LSD|GlobalMaxRatio|MaxRatioAction|InactiveSeedingTime|"
                         r"WebUI\\\\Port|WebUI\\\\Address|ReverseProxy|AlternativeUI)", k) and not SECRET.search(k):
                out(line.rstrip())
        out("```\n")
    for p in find(["categories.json"]):
        out(f"### qBittorrent categories ({rel(p)})\n```json")
        try:
            out(json.dumps(json.load(open(p)), indent=2))
        except Exception as e:
            out(str(e))
        out("```\n")


# ---------------------------------------------------------------- jellyfin
def section_jellyfin():
    roots = [os.path.dirname(p) for p in FILES
             if os.path.basename(p) == "options.xml" and os.sep + "root" + os.sep in p]
    if not roots:
        return
    out("## Jellyfin libraries\n")
    for d in sorted(set(roots)):
        paths = []
        try:
            for f in os.listdir(d):
                if f.endswith(".mblink"):
                    paths.append(open(os.path.join(d, f)).read().strip())
            xml = open(os.path.join(d, "options.xml"), encoding="utf-8", errors="replace").read()
            ctype = re.search(r"<ContentType>(.*?)</ContentType>", xml)
            langs = re.search(r"<PreferredMetadataLanguage>(.*?)</PreferredMetadataLanguage>", xml)
        except Exception:
            ctype = langs = None
        out(f"- {os.path.basename(d)}: paths={paths} type={ctype.group(1) if ctype else '?'} "
            f"lang={langs.group(1) if langs else '?'}")
    out()


# ---------------------------------------------------------------- misc
def section_misc():
    out("## Other config files found (names only)\n")
    pat = re.compile(r"(recyclarr|unpackerr|traefik|caddy|nginx|gluetun|flaresolverr|byparr|autobrr|"
                     r"cross-seed|tdarr|notifiarr|homepage|authelia|wireguard)", re.I)
    hits = sorted({rel(p).split(os.sep)[0] + "/.../" + os.path.basename(p)
                   for p in FILES if pat.search(p) and p.endswith((".yml", ".yaml", ".toml", ".conf", ".json", ".xml"))})
    for h in hits[:80]:
        out(f"- {h}")
    out()
    out("## Top-level folders\n")
    try:
        for r in ROOTS:
            out(f"- {r}: " + ", ".join(sorted(os.listdir(r))))
    except Exception as e:
        out(str(e))
    out()


def main():
    out(f"# Media stack inventory of {', '.join(ROOTS)}\n")
    for fn in (section_misc, section_compose,
               lambda: section_arr("sonarr.db", "Sonarr"),
               lambda: section_arr("radarr.db", "Radarr"),
               section_prowlarr, section_bazarr, section_jellyseerr, section_qbit, section_jellyfin):
        try:
            fn()
        except Exception as e:
            out(f"\n> section failed: {e}\n")


if __name__ == "__main__":
    main()
