# DarkGuardian (`dg`)

[English](README.md) | Français

[![CI](https://github.com/7Lavero/darkguardian/actions/workflows/ci.yml/badge.svg)](https://github.com/7Lavero/darkguardian/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/7Lavero/darkguardian?sort=semver)](https://github.com/7Lavero/darkguardian/releases/latest)
[![Go Reference](https://pkg.go.dev/badge/github.com/7Lavero/darkguardian.svg)](https://pkg.go.dev/github.com/7Lavero/darkguardian)
[![License: MIT](https://img.shields.io/github/license/7Lavero/darkguardian)](LICENSE)

Moteur CLI de chaos engineering **local, déterministe et rejouable**. `dg` enveloppe n'importe quelle commande dans un proxy HTTP/HTTPS qui injecte des pannes réseau, enregistre chaque décision dans une trace JSON, permet de rejouer exactement cette trace et de réduire une trace d'échec au minimal déclenchant le crash.

Pas de Docker, pas de Kubernetes, pas de daemon : un seul binaire.

## Le problème

Les pannes réseau sont intermittentes et difficiles à reproduire : un 503 ici, une connexion réinitialisée là, un corps tronqué sous charge. Les proxys existants savent simuler des fautes, mais une fois qu'un test échoue, reproduire exactement la même panne reste manuel. `dg` enregistre chaque décision de faute dans une trace, rejoue cette trace exactement, et `--shrink` la réduit à l'ensemble minimal de fautes qui déclenche encore l'échec.

## En quoi est-ce différent ?

- **Toxiproxy** est un proxy généraliste couramment utilisé pour simuler des conditions réseau, souvent exécuté comme un service séparé dans les environnements de test. **mitmproxy** est un proxy HTTP(S) interactif généraliste pour inspecter et modifier le trafic.
- DarkGuardian se concentre sur le rejeu déterministe des décisions de faute exactes enregistrées dans une trace et la réduction ddmin d'une trace en échec jusqu'à un ensemble minimal de fautes, sans infrastructure (un seul binaire, pas de daemon).
- DarkGuardian ne fait **pas** d'injection de fautes TCP/UDP brutes ; il cible le trafic HTTP/HTTPS passant par son proxy. L'interception HTTPS pour les clients qui utilisent le magasin de certificats système nécessite une configuration supplémentaire. Ce n'est pas une interface interactive d'inspection du trafic.

## Installation

Téléchargez un binaire depuis la [dernière release](https://github.com/7Lavero/darkguardian/releases/latest), ou utilisez un gestionnaire de paquets :

```bash
# macOS / Linux
brew install 7Lavero/tap/darkguardian
```

```powershell
# Windows
scoop bucket add darkguardian https://github.com/7Lavero/scoop-bucket
scoop install darkguardian
```

Ou compilez depuis les sources :

```bash
go install github.com/7Lavero/darkguardian/cmd/dg@latest
# ou, depuis le dépôt :
go build -o dg ./cmd/dg
```

Sur macOS récent, compilez avec un toolchain Go récent (Go 1.24 ou plus récent) ; les toolchains plus anciens peuvent produire des binaires rejetés par dyld.

## Quickstart (30 secondes)

Démarrez une cible locale dans un autre terminal :

```bash
python -m http.server 18080 --bind 127.0.0.1
```

Créez `chaos.yaml` :

```yaml
version: 1
rules:
  - name: inject-503
    faults:
      - type: http_error
        probability: 1.0
        status_codes: [503]
```

Puis lancez, rejouez et réduisez :

```bash
dg run --config chaos.yaml --include-local --seed 42 -- curl --fail -sS http://127.0.0.1:18080/
# [DG] seed=42
# [DG] #0001 GET 127.0.0.1/ (occ 1) -> INJECT status=503
# [DG] trace saved to .dg-trace.json
dg replay .dg-trace.json
dg replay --shrink .dg-trace.json
```

![Démo DarkGuardian](docs/demo.gif)

`dg init` génère une config commentée avec des probabilités réalistes. Si `--seed` est omis (et `defaults.seed` absent de la config), une seed aléatoire est générée et affichée. En cas de code de sortie non nul, la trace est sauvegardée dans `.dg-trace.json` et la commande de rejeu est affichée.

## Exemple de session

Transcription réelle capturée sur Windows via `powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\demo.ps1` (bruit raccourci ; aucune ligne inventée) :

```text
+ go build -o dg.exe ./cmd/dg
+ python -m http.server 18080 --bind 127.0.0.1
+ .\dg.exe run --include-local --seed 42 -- curl.exe --fail -sS http://127.0.0.1:18080/
[DG] seed=42
[DG] #0001 GET 127.0.0.1/ (occ 1) -> INJECT status=503
curl: (22) The requested URL returned error: 503
[DG] trace saved to .dg-trace.json
[DG] replay with: dg replay .dg-trace.json
run exit: 22
+ .\dg.exe replay .dg-trace.json
[DG] replay seed=42 command="curl.exe --fail -sS http://127.0.0.1:18080/"
[DG] #0001 GET 127.0.0.1/ (occ 1) -> INJECT status=503
curl: (22) The requested URL returned error: 503
replay exit: 22
+ .\dg.exe replay --shrink .dg-trace.json
[DG] replay seed=42 command="curl.exe --fail -sS http://127.0.0.1:18080/"
[DG] shrink #1: testing 1 fault(s)
curl: (22) The requested URL returned error: 503
[DG] shrink #2: testing 0 fault(s)
ok
[DG] reduced 1 -> 1 fault(s) in 2 replay(s)
[DG] minimal trace saved to .dg-trace.min.json
[DG] replay with: dg replay .dg-trace.min.json
[DG] #0001 GET 127.0.0.1/ (occ 1) -> INJECT status=503
curl: (22) The requested URL returned error: 503
shrink exit: 22
```

## Commandes

| Commande | Description |
| --- | --- |
| `dg init [--force]` | Crée un `darkguardian.yaml` commenté avec des règles par défaut. |
| `dg run [--seed N] [--config path] [--out trace.json] [--include-local] -- <cmd> [args...]` | Lance la commande derrière le proxy. |
| `dg replay [--shrink] [--include-local] <trace.json>` | Rejoue les fautes enregistrées ; `--shrink` isole le sous-ensemble minimal. |
| `dg fuzz [--runs 20] [--concurrency 1] [--keep-going] [--include-local] -- <cmd> [args...]` | Teste plusieurs seeds et sauvegarde les traces d'échec. |

Les options de `run`/`fuzz` doivent précéder le `--` ; tout ce qui suit est transmis tel quel à la commande enfant.

## Configuration

```yaml
version: 1
defaults:
  seed: 42          # optionnel ; --seed est prioritaire
rules:
  - name: "api-instability"
    match_host: "*"     # "*", wildcard (*, ?) ou "re:<regex>"
    match_path: "*"     # chemin uniquement, sans query string
    faults:
      - type: "latency"
        probability: 0.20
        min_ms: 300
        max_ms: 2000
      - type: "http_error"
        probability: 0.10
        status_codes: [500, 502, 503, 429]
      - type: "connection_reset"
        probability: 0.05
      - type: "corrupt_body"
        probability: 0.05
        corrupt_ratio: 0.02   # fraction d'octets retournés (défaut 0.02)
        truncate: false       # true = couper le corps au lieu de le corrompre
```

| Type | Paramètres | Effet |
| --- | --- | --- |
| `latency` | `min_ms`, `max_ms` | Attend une durée aléatoire avant de transmettre. |
| `http_error` | `status_codes` | Renvoie directement un statut d'erreur, sans appeler l'amont. |
| `connection_reset` | — | Ferme brutalement la connexion. |
| `corrupt_body` | `corrupt_ratio`, `truncate` | Corrompt ou tronque le corps de la réponse amont. |

Les règles correspondantes sont toutes évaluées ; les latences s'additionnent, le premier `http_error` gagne et un `connection_reset` court-circuite la réponse. Une requête sans faute est journalisée `-> PASS`.

## Rejouabilité et réduction

La trace (version 2) contient la seed, la commande exacte et, pour chaque requête, son empreinte `METHOD host/path`, son numéro d'occurrence par empreinte et les fautes appliquées avec un identifiant stable. L'identifiant d'une faute est un hash FNV-1a 64 calculé sur des champs ordonnés ; il ne dépend ni du numéro séquentiel ni de l'ordre d'arrivée des requêtes concurrentes. Le rejeu n'utilise **aucun PRNG** : il réapplique strictement les fautes enregistrées, appariées par `(empreinte, occurrence)`. Une requête sans faute enregistrée ou une faute jamais déclenchée produit un avertissement.

`--shrink` applique l'algorithme ddmin : il retire progressivement des blocs de fautes tant que l'application échoue encore, puis écrit `<trace>.min.json`. Chaque essai relance un processus enfant propre ; les effets de bord de la commande (fichiers, base de données, appels externes) sont donc rejoués à chaque essai.

## Trafic local

Par défaut, `localhost`, `127.0.0.1` et `::1` sont ajoutés à `NO_PROXY` : les services locaux ne passent pas par le proxy. `--include-local` (disponible sur `run`, `replay` et `fuzz`) supprime ces entrées par défaut tout en préservant les valeurs `NO_PROXY`/`no_proxy` déjà présentes. Le choix est enregistré dans la trace (`include_local`) et `dg replay` le réutilise.

```bash
dg run --include-local --seed 42 -- curl http://127.0.0.1:8080/api/users
```

Observé sur Windows avec `dg run --include-local` et un serveur HTTP Python local :

| Client | Loopback via proxy avec `--include-local` | Notes |
| --- | --- | --- |
| curl | oui | Testé avec `curl.exe --fail -sS http://127.0.0.1:18084/` ; 503 injecté observé. |
| Python `urllib` | oui | Testé avec `python -c ... urllib.request ... http://127.0.0.1:18084/` ; 503 injecté observé. |
| Node.js `fetch` (`NODE_USE_ENV_PROXY=1`) | oui | Testé avec `node -e ... fetch('http://127.0.0.1:18084/')` ; 503 injecté observé. |
| Go `net/http` | non (observé) | Testé avec un petit client Go (`testdata/gohttpclient/main.go`). Avec `--include-local`, `http://127.0.0.1:18081/` et `http://127.0.0.2:18081/` ont renvoyé `200` (proxy contourné) ; `http://192.168.56.1:18081/` a renvoyé le `503` injecté. Le comportement loopback de Go a été observé, pas supposé. |
| Go `net/http` HTTPS via proxy | non testé | Non couvert par cette matrice loopback locale. |
| Clients Java / magasin de certificats système | non testé | Non couvert ; la configuration du magasin système est distincte des variables CA injectées. |

## HTTPS

Le proxy accepte le HTTP classique et les tunnels `CONNECT`. Le TLS dans un tunnel `CONNECT` est intercepté avec une autorité de certification générée en mémoire pour chaque exécution. Le HTTP en clair dans un tunnel `CONNECT` est aussi pris en charge, ce qui est nécessaire pour Node.js 22/24. Le certificat CA est écrit dans un fichier temporaire et injecté dans l'environnement de l'enfant via `SSL_CERT_FILE`, `REQUESTS_CA_BUNDLE`, `CURL_CA_BUNDLE`, `NODE_EXTRA_CA_CERTS` et `GIT_SSL_CAINFO`. Les bundles existants référencés par ces variables sont ajoutés au fichier temporaire.

`dg` définit automatiquement `NODE_USE_ENV_PROXY=1` et `NODE_EXTRA_CA_CERTS` pour le processus enfant ; les utilisateurs de Node.js n'ont rien à configurer. La prise en charge native du proxy nécessite Node.js 22.21+ (ou 24.5+ pour `http.request`/`https.request` et 24.0+ pour `fetch()`) ; voir la [documentation officielle Node.js](https://nodejs.org/learn/http/enterprise-network-configuration).

| Client | HTTP via proxy | HTTPS via CA injectée |
| --- | --- | --- |
| curl Schannel (Windows) | testé | non couvert : utilise le magasin de certificats Windows |
| Python `urllib` | testé | testé |
| Node.js `fetch` (`NODE_USE_ENV_PROXY=1`) | testé (Node 22/24/26) | testé (Node 22/24/26) |
| curl OpenSSL | supporté par les variables d'environnement | non disponible sur cette machine |
| Git OpenSSL | supporté via `GIT_SSL_CAINFO` | non testé ici |

Les clients qui utilisent le magasin de certificats système (Java, Schannel sur Windows, navigateurs) doivent être configurés séparément ou utilisés en HTTP.

## Limitations connues

Le nettoyage après Ctrl-C est couvert par un test d'annulation automatisé. Un panic forcé sur la goroutine qui exécute `executeOnce` (le chemin d'exécution normal ; dans le CLI, c'est la goroutine principale) est couvert par un test automatisé qui vérifie la suppression différée du fichier CA. Un panic dans une goroutine du proxy n'est pas couvert par ce test : les gestionnaires du proxy n'ont pas de `recover` dédié, `net/http` rattrape lui-même les panics des gestionnaires de requêtes, mais un panic non rattrapé dans la goroutine `Serve` du proxy en arrière-plan terminerait le processus avant l'exécution du nettoyage différé. Un arrêt forcé (ou un tel panic non rattrapé) peut encore laisser le fichier de certificat public ; un lancement ultérieur ne supprime un résidu que si son nom `dg-ca-<pid>-<digits>.pem` enregistre un PID propriétaire qui n'est plus actif et que le fichier date de plus de 24 heures. Les fichiers dont le PID propriétaire n'est pas analysable sont laissés intacts.

## Développement

```bash
go build ./...
go test ./...
go test -race ./...   # nécessite un compilateur C (cgo)
go vet ./...
gofmt -l .
```

## Retours

Questions et idées : [GitHub Discussions](https://github.com/7Lavero/darkguardian/discussions). Bugs et demandes de fonctionnalités : [issues](https://github.com/7Lavero/darkguardian/issues).

## Contribution

Voir [CONTRIBUTING.md](CONTRIBUTING.md). Pour signaler une vulnérabilité, suivez [SECURITY.md](SECURITY.md).

## Licence

MIT ; voir [LICENSE](LICENSE).
