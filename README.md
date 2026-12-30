# Homematic MQTT

Add-on für RaspberryMatic, OpenCCU und CCU3, das Homematic- und Homematic-IP-Geräte
per MQTT an Home Assistant anbindet. Home Assistant findet die Geräte über MQTT
Discovery von selbst, sie müssen nicht einzeln eingerichtet werden.

Das Projekt ist aus der [XML-API](https://github.com/homematic-community/XML-API)
hervorgegangen, enthält deren HTTP-Schnittstelle aber nicht mehr. Beide Add-ons
lassen sich nebeneinander installieren.

## Unterstützte Geräte

Eine Geräteliste gibt es nicht: Der Dienst fragt die Beschreibung jedes Geräts bei der
CCU ab. Neue Gerätetypen funktionieren daher, sobald die CCU sie kennt.

| Homematic | Home Assistant |
|---|---|
| Schaltaktoren | `switch` |
| Dimmer | `light` |
| Jalousien und Rollläden | `cover` |
| Fenster-, Bewegungs- und Präsenzmelder | `binary_sensor` |
| Taster und Fernbedienungen | `event` |
| Messwerte | `sensor` |
| Unbekannte Datenpunkte | passend zum Datentyp, einstellbare sind zunächst deaktiviert |

Noch nicht umgesetzt:

- Thermostate erscheinen als einzelne Werte, nicht als `climate`.
- Die Lamellen von Jalousien lassen sich nicht über das `cover` verstellen.
- Systemvariablen, Programme und CUxD-Geräte werden nicht übertragen.

## Installation

1. Paket bauen (`./build.sh`, benötigt Go).
2. In der WebUI unter *Einstellungen » Systemsteuerung » Zusatzsoftware*
   `dist/homematic-mqtt-<Version>.tar.gz` installieren.
3. Dort beim Add-on auf *Einstellen* klicken und den MQTT-Broker eintragen.

Nach der Installation ist **Nur lesen** aktiv: Werte werden übertragen, Befehle aus Home
Assistant aber nicht ausgeführt. Zum Steuern den Haken auf der Einstellungsseite entfernen.

Bei der Deinstallation werden auch die Einstellungen und die Einträge auf dem Broker gelöscht.

## Topics

| Topic | Inhalt |
|---|---|
| `homematic/bridge/state` | `online` oder `offline` |
| `homematic/status/<Gerät>/<Kanal>/<Datenpunkt>` | aktueller Wert (retained) |
| `homematic/status/<Gerät>/<Kanal>/event` | Tastendruck, z. B. `{"event_type":"press_short"}` |
| `homematic/set/<Gerät>/<Kanal>/<Datenpunkt>` | Befehl |
| `homeassistant/device/hm_<Gerät>/config` | Discovery |

Beispiel: `homematic/set/ABC1234567/1/LEVEL` mit `0.5` dimmt auf 50 %. Jalousien nehmen
zusätzlich `OPEN`, `CLOSE` und `STOP` unter `COVER` an. Befehle mit Retain-Flag und
Schreibzugriffe auf den Wartungskanal 0 werden ignoriert.

Geht eine Meldung der CCU verloren, wäre der Wert auf dem Broker bis zur nächsten Meldung
falsch. Deshalb vergleicht der Dienst die Werte etwa jede Minute mit denen, die in der CCU
gespeichert sind, und sendet nur Abweichungen. Das verursacht keinen Funkverkehr. Jede
Korrektur steht als `missed event, state corrected` im Protokoll.

## Betrieb ohne Add-on

Der Dienst läuft auch auf einem anderen Rechner, wenn die CCU ihn über den Callback-Port
(Standard 9126) erreichen kann und ihre Firewall den Zugriff erlaubt:

```
cp config.example.json config.json      # anpassen
go run ./cmd/homematic-mqtt run
```

Weitere Befehle: `snapshot` und `plan` zeigen, was für die eigenen Geräte angelegt würde,
`purge` löscht alle eigenen Einträge vom Broker.

Das Protokoll steht auf der CCU im Systemprotokoll unter `homematic-mqtt`.

## Lizenz

GPL-3.0, siehe [LICENSE](LICENSE).
