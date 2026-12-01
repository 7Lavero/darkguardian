# DarkGuardian (`dg`)

Moteur CLI de chaos engineering **local, déterministe et rejouable**. `dg` enveloppe n'importe quelle commande dans un proxy HTTP/HTTPS qui injecte des pannes réseau, enregistre chaque décision dans une trace JSON, permet de rejouer exactement cette trace et de réduire une trace d'échec au minimal déclenchant le crash.

Pas de Docker, pas de Kubernetes, pas de daemon : un seul binaire.

## Installation

```bash
go install github.com/7Lavero/darkguardian/cmd/dg@latest
# ou, depuis le dépôt :
go build -o dg ./cmd/dg
```

## Quickstart

```bash
dg init                                   # génère darkguardian.yaml
dg run --seed 42 -- curl http://localhost:8080/api/users
# [DG] seed=42
# [DG] #01 GET localhost/api/users -> INJECT latency=840ms + status=503
```

Si `--seed` est omis (et `defaults.seed` absent de la config), une seed aléatoire est générée et affichée.

En cas de code de sortie non nul, la trace est sauvegardée dans `.dg-trace.json` et la commande de rejeu est affichée :

```bash
dg replay .dg-trace.json                  # rejeu strict, hasard désactivé
dg replay --shrink .dg-trace.json         # ddmin -> .dg-trace.min.json
```

## Commandes

| Commande | Description |
| --- | --- |
| `dg init [--force]` | Crée un `darkguardian.yaml` commenté avec des règles par défaut. |
| `dg run [--seed N] [--config path] [--out trace.json] -- <cmd> [args...]` | Lance la commande derrière le proxy. |
| `dg replay [--shrink] <trace.json>` | Rejoue les fautes enregistrées ; `--shrink` isole le sous-ensemble minimal. |
| `dg fuzz [--runs 20] [--concurrency 1] [--keep-going] -- <cmd> [args...]` | Teste plusieurs seeds et sauvegarde les traces d'échec. |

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

## HTTPS

Le proxy gère `CONNECT` en établissant un tunnel TLS avec une autorité de certification générée en mémoire pour chaque exécution. Le certificat CA est écrit dans un fichier temporaire et injecté dans l'environnement de l'enfant via `SSL_CERT_FILE`, `REQUESTS_CA_BUNDLE`, `CURL_CA_BUNDLE`, `NODE_EXTRA_CA_CERTS` et `GIT_SSL_CAINFO`. Les bundles existants référencés par ces variables sont ajoutés au fichier temporaire.

Clients couverts : Go, Python `requests`, Node.js, curl OpenSSL, Git OpenSSL. Les clients qui utilisent le magasin de certificats système (Java, Schannel sur Windows, navigateurs) doivent être configurés séparément ou utilisés en HTTP. `NO_PROXY` est préservé et complété avec `localhost,127.0.0.1,::1`.

## Développement

```bash
go build ./...
go test ./...
go test -race ./...
go vet ./...
gofmt -l .
```
