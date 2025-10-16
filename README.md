# 1Password aware Go module proxy

Dieser Dienst stellt einen Go Proxy zur Verfügung, der Anfragen für private Module
transparent bedienen kann, indem er Zugangsdaten aus 1Password bezieht. Dadurch
entfällt die Pflege manueller `.netrc`-Dateien oder das periodische Rotieren von
Personal Access Tokens.

## Features

- HTTP-kompatibler GoProxy Handler auf Basis von [`github.com/goproxy/goproxy`]
- `GIT_ASKPASS`-Integration: Der Go-Toolchain wird ein AskPass-Handler zur
  Verfügung gestellt, der benötigte Zugangsdaten zur Laufzeit aus 1Password
  liest.
- Unterstützung für mehrere Repositories/Hosts via YAML-Konfiguration.
- Optionale Zwischenspeicherung von Artefakten auf der Festplatte.
- OS-agnostische Implementierung ohne Shell-Skripte (unterstützt Windows, macOS
  und Linux).

## Voraussetzungen

- Go 1.22 oder neuer zum Bauen.
- 1Password CLI (`op` bzw. `op.exe`) im `PATH` oder explizit in der
  Konfiguration angegeben.
- Bestehende 1Password-Anmeldung (z. B. via `eval $(op signin ...)` oder via
  Dienstkonto/Service Token). Optional kann ein `ot-cli-helper` genutzt werden,
  um Sitzungen automatisch zu erneuern; hierfür reicht es aus, den Helper vor dem
  Start des Proxys auszuführen.

## Konfiguration

Die Konfiguration erfolgt über eine YAML-Datei. Ein Beispiel findet sich in
`config.example.yaml`:

```yaml
server:
  listen_address: ":8080"

proxy:
  cache_dir: "./cache"

onepassword:
  binary: "op"            # optional, Standard: op/op.exe
  account: "my-account"    # optional, wenn mehrere Accounts eingerichtet sind
  timeout: 10s              # optionales Timeout für CLI-Aufrufe

repositories:
  - host: "github.com"
    module_prefix: "github.com/myorg/"
    item: "Private Repo Token"
    vault: "Engineering"
    username_field: "username"
    password_field: "password"
    static_username: "git"
```

- `host` bestimmt, für welche Git-Hostnamen der AskPass-Handler greift.
- `module_prefix` erlaubt die Zuordnung anhand von Go Modulpfaden.
- `item`/`vault` definieren, welches 1Password-Item gelesen werden soll.
- `username_field`, `password_field` (oder `token_field`) geben an, welche Felder
  aus dem Item verwendet werden.
- `static_username` kann genutzt werden, um z. B. bei Token-Authentifizierung
  immer denselben Nutzernamen zu setzen (`git`, `token`, ...).

## Betrieb

```bash
go build -o goproxy
./goproxy --config /pfad/zur/config.yaml
```

Setzen Sie `GOPROXY=http://<host>:8080,direct` in den Konsolen oder CI-Umgebungen,
um den Proxy zu verwenden. Der Dienst startet ebenfalls einen AskPass-Handler,
der automatisch vom internen `GoFetcher` genutzt wird.

## Sicherheitshinweise

- Der AskPass-Handler ruft das 1Password CLI pro Anforderung auf und speichert
  keine Zugangsdaten auf der Festplatte.
- Stellen Sie sicher, dass der Dienst nur innerhalb vertrauenswürdiger Netze
  erreichbar ist.
- Die Cache-Funktion legt heruntergeladene Module im Klartext ab. Nutzen Sie
  verschlüsselte Laufwerke oder deaktivieren Sie den Cache bei Bedarf.
