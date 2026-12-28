<p align="center">
  <img src="web/public/icon.svg" alt="" width="88">
</p>
<h1 align="center">phonehome</h1>
<p align="center"><b>Welches Gerät zu Hause sendet wie viel an wen?</b></p>
<p align="center"><a href="README.md">English</a> · Deutsch</p>

Der Lautsprecher in der Küche, der Fernseher, die Kamera, die Waschmaschine: Sie alle reden den ganzen Tag mit irgendwem. phonehome zeigt, wie viel
und mit wem, und sagt Bescheid, wenn sich ein Gerät plötzlich anders verhält. Es liest die Zähler, die dein Linux-Router ohnehin führt. Kein
Mitschneiden von Paketen, keine Cloud, keine Software auf den Geräten.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: light)" srcset="docs/screenshots/de/overview-light.png">
    <img src="docs/screenshots/de/overview.png" alt="Übersicht: Bänder von den Geräten links zu den Diensten rechts, so breit wie die Datenmenge">
  </picture>
</p>

> **Stand:** jung. Es läuft in einem Haushalt und wird so weitergegeben, wie es ist. Die Seite spricht Deutsch und Englisch, die Dokumente sind auf Englisch. Die Bilder
> zeigen einen erfundenen Haushalt, denselben wie in der Demo.

## Was es kann

**Ein Klick öffnet eine Kategorie.** Ihre Geräte einzeln, und mit wem jedes von ihnen spricht.

<picture><source media="(prefers-color-scheme: light)" srcset="docs/screenshots/de/group-light.png"><img src="docs/screenshots/de/group.png" alt="Die Kategorie der Lautsprecher, aufgeklappt: links fünf Lautsprecher, rechts Amazon Alexa, Messdaten, Spotify und andere"></picture>

**Auffälliges.** Weit mehr gesendet als sonst, ein neues Ziel, ein neues Gerät, ein Gerät, das am DNS des Hauses vorbeigeht. Auf der Seite, und auf Wunsch als Nachricht über
Pushover oder E-Mail.

<picture><source media="(prefers-color-scheme: light)" srcset="docs/screenshots/de/events-light.png"><img src="docs/screenshots/de/events.png" alt="Auffälliges: Eine Kamera spricht mit einem neuen Ziel, eine Waschmaschine ebenso"></picture>

| | |
| --- | --- |
| <picture><source media="(prefers-color-scheme: light)" srcset="docs/screenshots/de/device-light.png"><img src="docs/screenshots/de/device.png" alt="Ein Gerät über 30 Tage"></picture> **Jedes Gerät im Zeitverlauf.** Was es gesendet und empfangen hat, nach Dienst, für einen Tag bis zu einem Jahr. Darunter, woran jeder Dienst erkannt wurde, in welchem Land er steht, und die Namen der Gegenstellen. | <picture><source media="(prefers-color-scheme: light)" srcset="docs/screenshots/de/devices-light.png"><img src="docs/screenshots/de/devices.png" alt="Alle Geräte mit Kategorie, Adresse und Mengen"></picture> **Kennt deine Geräte.** Lautsprecher, Fernseher, Konsolen, Hausgeräte, Kameras und Smartphones werden an mDNS, DHCP-Name und Hersteller erkannt; Namen und Räume können aus NetBox kommen, das du auf der Seite verbindest. Was du selbst wählst, gilt immer. |
| <picture><source media="(prefers-color-scheme: light)" srcset="docs/screenshots/de/settings-light.png"><img src="docs/screenshots/de/settings.png" alt="Einstellungen: wie genau jede Kategorie erfasst wird"></picture> **Du entscheidest, wie genau.** Dienste, nur Summen oder gar nichts, für jede Kategorie von Geräten. | <picture><source media="(prefers-color-scheme: light)" srcset="docs/screenshots/de/phone-overview-light.png"><img src="docs/screenshots/de/phone-overview.png" alt="Die Übersicht auf dem Smartphone" width="190"></picture> <picture><source media="(prefers-color-scheme: light)" srcset="docs/screenshots/de/phone-events-light.png"><img src="docs/screenshots/de/phone-events.png" alt="Auffälliges auf dem Smartphone" width="190"></picture> **Auch auf dem Smartphone,** mit eigenem Aufbau, dunkel und hell. [Weitere Bilder](docs/gallery.de.md) |

## Ausprobieren

Eine Demo mit zehn Wochen eines erfundenen Haushalts. Sie braucht weder Router noch Anmeldung und spricht mit keinem anderen Rechner. Mit Go 1.27 und
Node 24 oder neuer:

```sh
git clone https://github.com/hobbyquaker/phonehome.git
cd phonehome
DEMO_LANG=de make demo        # http://127.0.0.1:8096
```

## So funktioniert es

```mermaid
flowchart LR
    devices["Geräte zu Hause"] <--> router
    subgraph router["Linux-Router"]
        kernel["Kernel: Tabelle der Verbindungen"] -- "einmal in der Minute" --> feeder["phonehome-feeder"]
    end
    router <--> internet(("Internet"))
    feeder -- "Summen, über HTTPS" --> server["phonehome: Namen, Summen, Auffälliges"]
    server --> page["Seite im Browser"]
```

- **`phonehome-feeder`** läuft auf dem Router. Einmal in der Minute liest er die Tabelle der Verbindungen des Kernels (conntrack), rechnet im Arbeitsspeicher zusammen und schickt
  die Summen. Er öffnet keinen Port, schreibt nichts auf die Platte und fasst weder Firewall noch DNS an. Ist der Server weg, hebt er die Summen einiger Stunden auf.
- **`phonehome`** läuft auf einem anderen Rechner, zum Beispiel in einem kleinen Container. Es weiß, welcher Betreiber und welcher Dienst hinter einer Adresse steckt, legt
  die Summen in einer SQLite-Datei ab, sucht nach Auffälligem und zeigt die Seite hinter einer Anmeldung: mit einem Passwort oder über deinen OpenID-Connect-Anbieter.
- **Namen (auf Wunsch):** Eine Adresse in einer Cloud sagt wenig. Der Feeder kann die **Antworten** des DNS-Servers auf dem Router mitlesen, dann wird aus
  „Amazon-Cloud“ „Alexa“ ([docs/dns-names.md](docs/dns-names.md)).

**Was es den Router kostet:** Eine Runde mit 1.500 Verbindungen brauchte 7 ms Prozessorzeit und 11 MB Arbeitsspeicher, auf einem Arbeitsplatzrechner; ein kleiner Router braucht
länger, und `phonehome-feeder -check` sagt dir, wie lange es auf deinem dauert. Der Dienst läuft mit der niedrigsten Priorität und festen Grenzen. Alle Zahlen, auch dazu,
wie genau die Summen sind: [docs/measurements.md](docs/measurements.md).

## Was gespeichert wird, und was nicht

Aus so einem Werkzeug könnte leicht eines werden, das Menschen überwacht. Deshalb hängt es vom Gerät ab, wie genau es erfasst wird:

| Gerät | Gespeichert |
| --- | --- |
| Lautsprecher, Fernseher, Mediaplayer, Spielkonsolen, Kameras, Hausgeräte und andere Dinge | Summen je Dienst oder Betreiber; Namen der Gegenstellen je Tag, 30 Tage lang |
| Smartphones, Computer, Server und alles, was noch nicht zugeordnet ist | nur wie viel, nie an wen. Die Ziele verlassen nicht einmal den Router |
| Gäste | nichts |

Nie gespeichert werden einzelne Verbindungen, genaue Adressen der Gegenseite und Listen von DNS-Anfragen. Jede Kategorie lässt sich auf der Seite auf weniger oder mehr stellen;
weniger zu wählen löscht auch, was schon da ist. Nichts über dein Zuhause wird draußen nachgefragt: Die Liste der Netzbetreiber wird als
Ganzes geholt. Die Datenbank bleibt klein, etwa 22 MB nach einem Jahr mit 30 Geräten. Alles im Einzelnen, mit Fristen: [docs/privacy.md](docs/privacy.md).

## Was es nicht kann

- Sehen, **was** gesendet wird, oder welche App auf dem Fernseher es sendet.
- Alles benennen. Ohne Namen der Gegenstelle ist nur der Betreiber einer Cloud sicher. Dann steht auf der Seite „Dienst unbekannt“, statt zu raten.
- Verkehr sehen, der nicht über den Router geht: zwischen Geräten eines Netzes oder über Mobilfunk.
- Schützen. Es schaut zu; es sperrt nichts.

## Installieren

Du brauchst

- einen Router mit **Linux**, auf dem du ein Programm als root ausführen kannst, amd64 oder arm64 (zum Beispiel einen selbst gebauten mit Debian und nftables oder iptables). Router
  ohne root-Zugang, etwa eine FRITZ!Box, und solche mit BSD, etwa OPNsense, gehen nicht;
- einen Rechner oder Container für den Server, 512 MB Arbeitsspeicher sind reichlich, mit einem **Reverse Proxy**, der TLS übernimmt.

Für die Anmeldung genügt ein Benutzer mit einem Passwort. Wenn du einen **OpenID-Connect-Anbieter** hast, nimm stattdessen den; ausprobiert mit authentik, Keycloak, Authelia und Pocket ID:
[docs/sign-in.md](docs/sign-in.md).

Im Einsatz ist es bisher mit einem selbst gebauten Debian-Router. **OpenWrt** sollte gehen, wurde aber nur in einem Container ausprobiert; was bekannt ist, steht in
[docs/deployment.md](docs/deployment.md#openwrt).

Richte zuerst den Server ein, als Container (`ghcr.io/hobbyquaker/phonehome`, siehe [compose.example.yml](compose.example.yml)) oder als einfaches Programm mit systemd, danach
den Feeder. [docs/deployment.md](docs/deployment.md) führt Schritt für Schritt hindurch, mit einem Blick vor jeder Änderung am Router und dem Weg
zurück. Die Programme liegen bei den [Releases](https://github.com/hobbyquaker/phonehome/releases).

## Dokumente

Alle auf Englisch.

| | |
| --- | --- |
| [Installation](docs/deployment.md) | Server, Reverse Proxy, Container, Feeder auf dem Router, Aktualisieren, Sicherung, wenn etwas nicht stimmt |
| [Anmeldung](docs/sign-in.md) | ein Passwort; oder [OpenID Connect](docs/oidc.md) Schritt für Schritt für vier Anbieter, eigene CA, Fehlermeldungen |
| [Alle Einstellungen](docs/configuration.md) | jede Variable von Server und Feeder, NetBox |
| [Privatsphäre](docs/privacy.md) | was über wen gespeichert wird, wie lange, und was das Haus verlässt |
| [Namen aus DNS](docs/dns-names.md) | wie aus „Amazon-Cloud“ „Alexa“ wird |
| [Dashboards](docs/dashboards.md) | Lesezugriff für ein Dashboard, Überwachung |
| [Messungen](docs/measurements.md) | Prozessorzeit, Genauigkeit, Größe der Datenbank |

## Mehr

- [CHANGELOG.md](CHANGELOG.md), [CONTRIBUTING.md](CONTRIBUTING.md): wie dieses Repository zur Entwicklung steht und wie du ein Problem meldest
- [SECURITY.md](SECURITY.md): Sicherheitslücken, bitte nicht als Issue

## Lizenz

phonehome ist freie Software unter der **GNU Affero General Public License, nur Version 3** (`AGPL-3.0-only`); der volle Text steht in
[LICENSE](LICENSE). Kurz: benutzen, ändern und weitergeben, unter derselben Lizenz. Wer eine geänderte Fassung für andere betreibt, muss
ihnen den Quelltext anbieten.

Was eingebaut ist, behält seine eigene Lizenz; die Texte stehen in
[internal/licenses](internal/licenses/THIRD-PARTY-LICENSES.txt) und kommen mit `phonehome licenses`. Woher die Namen von Diensten und
Betreibern stammen, steht in [NOTICE.md](NOTICE.md).
