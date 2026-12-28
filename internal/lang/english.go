package lang

// names of destinations that are words. They are stored in German; TestNames compares them with internal/rules.
var names = map[string]string{
	"Nicht aufgeschlüsselt":         "Not broken down",
	"Sehr viele Ziele":              "Very many destinations",
	"Unbekannt":                     "Unknown",
	"Uhrzeit":                       "Time",
	"Google Uhrzeit":                "Google time",
	"Amazon-Cloud":                  "Amazon Cloud",
	"Google-Cloud":                  "Google Cloud",
	"Oracle-Cloud":                  "Oracle Cloud",
	"Alibaba-Cloud":                 "Alibaba Cloud",
	"Tencent-Cloud":                 "Tencent Cloud",
	"Huawei-Cloud":                  "Huawei Cloud",
	"Fremdes DNS":                   "Foreign DNS",
	"Amazon Messdaten":              "Amazon metrics",
	"ARD und ZDF":                   "ARD and ZDF",
	"Absturz- und Nutzungsberichte": "Crash and usage reports",
}

// english has every text of the server that a person reads. TestCatalogue fails for one that is missing or no longer used.
var english = map[string]string{
	dnsAt + "%s":         "DNS at %s",
	unknownDevice + "%s": "Unknown device %s",
	"Entwicklung":        "Development",

	// Answers of the API
	"Bitte neu anmelden.": "Please sign in again.",
	"Interner Fehler. Einzelheiten stehen im Protokoll des Dienstes.": "Internal error. The details are in the log of the service.",
	"Die Anfrage ist größer als %d Bytes.":                            "The request is larger than %d bytes.",
	"Dieser Name gehört nicht zu diesem Dienst (PH_BASE_URL).":        "This name does not belong to this service (PH_BASE_URL).",
	"Abgelehnt: Die Anfrage kommt nicht von dieser Seite.":            "Refused: the request does not come from this page.",
	"Nicht gefunden.":                           "Not found.",
	"Diese Adresse gibt es nicht.":              "There is no such address.",
	"Diesen Zeitraum gibt es nicht.":            "There is no such range of time.",
	"Es fehlt das Ziel.":                        "The destination is missing.",
	"Der Name darf höchstens 60 Zeichen haben.": "The name may have 60 characters at most.",
	"Diese Kategorie gibt es nicht.":            "There is no such category.",
	"Diese Einstellung gibt es nicht.":          "There is no such setting.",
	"Diese Regel gibt es nicht.":                "There is no such rule.",
	"Diese Sprache gibt es nicht.":              "There is no such language.",
	"Der Faktor muss zwischen 2 und 1000 liegen, die Menge zwischen 1 und 1.000.000 MB.": "The factor has to be between 2 and 1000, the amount between 1 and 1,000,000 MB.",
	"Die Testnachricht wurde nicht angenommen.":                                          "The test message was not accepted.",

	// Sign-in with a password
	"Name oder Passwort ist falsch.":                      "The name or the password is wrong.",
	"Zu viele Versuche. Bitte in %d Minuten noch einmal.": "Too many tries. Please try again in %d minutes.",

	// NetBox
	"NetBox ist auf dem Server eingestellt (PH_NETBOX_URL) und lässt sich hier nicht ändern.":       "NetBox is set on the server (PH_NETBOX_URL) and cannot be changed here.",
	"Die Rollen sind auf dem Server eingestellt (PH_ROLE_KINDS) und lassen sich hier nicht ändern.": "The roles are set on the server (PH_ROLE_KINDS) and cannot be changed here.",
	"Die Adresse muss mit http:// oder https:// beginnen, zum Beispiel https://netbox.example.org.": "The address has to begin with http:// or https://, for example https://netbox.example.org.",
	"Bitte das Token eingeben.": "Please enter the token.",
	"Bitte das Token neu eingeben: Das gespeicherte gilt nur für die bisherige Adresse.":                                                     "Please enter the token again: the stored one is only for the address it was saved with.",
	"Das sieht nicht wie ein Token aus. Es besteht nur aus Buchstaben, Ziffern und wenigen Zeichen, ohne Leerzeichen.":                       "This does not look like a token. It has only letters, digits and a few signs, no spaces.",
	"Das ist kein Zertifikat. Es beginnt mit -----BEGIN CERTIFICATE-----.":                                                                   "This is not a certificate. One begins with -----BEGIN CERTIFICATE-----.",
	"Das ist ein geheimer Schlüssel. Hierher gehört nur das Zertifikat der CA.":                                                              "This is a private key. Only the certificate of the CA belongs here.",
	"Danach werden weniger Einzelheiten gespeichert, betroffene Geräte: %d. Ihre bisherigen Ziele und Namen werden dann endgültig gelöscht.": "Fewer details will be stored after that, devices affected: %d. Their destinations and names so far will then be deleted for good.",
	"Der Name dieser Adresse ist nicht bekannt":                                                                                              "The name in this address is not known",
	"Unter dieser Adresse nimmt niemand Verbindungen an":                                                                                     "Nobody accepts connections at this address",
	"NetBox hat nicht rechtzeitig geantwortet":                                                                                               "NetBox did not answer in time",
	"NetBox antwortet nicht": "NetBox does not answer",
	"Das Zertifikat stammt von einer CA, der dieser Server nicht vertraut. Trag sie unter „Eigene CA“ ein": "The certificate comes from a CA this server does not trust. Enter it under “Own CA”",
	"Das Zertifikat ist für einen anderen Namen ausgestellt":                                               "The certificate was issued for another name",
	"Das Zertifikat ist abgelaufen oder noch nicht gültig":                                                 "The certificate has expired or is not valid yet",
	"Dort wird kein HTTPS gesprochen. Vielleicht beginnt die Adresse mit http://":                          "HTTPS is not spoken there. Perhaps the address begins with http://",
	"NetBox lehnt das Token ab": "NetBox refuses the token",
	"Das Token darf „%s“ nicht lesen. Es braucht in NetBox das Recht „view“ dafür": "The token may not read “%s”. It needs the permission “view” for that in NetBox",
	"Diese Adresse leitet woandershin weiter. Trag die endgültige Adresse ein":     "This address redirects to another one. Enter the final address",
	"Unter dieser Adresse ist kein NetBox":                                         "There is no NetBox at this address",
	"NetBox antwortet mit %s":                                                      "NetBox answers with %s",
	"NetBox antwortet mit etwas Unlesbarem":                                        "NetBox answers with something unreadable",
	"NetBox hat zu viele Einträge":                                                 "NetBox has too many entries",

	// Access for dashboards
	"Bitte einen Namen eingeben.":                                                  "Please enter a name.",
	"Es gibt schon ein Token mit diesem Namen.":                                    "There is already a token with this name.",
	"Mehr als %d Token gehen nicht. Lösch zuerst eines, das niemand mehr braucht.": "There can be no more than %d tokens. Delete one first that nobody needs any more.",

	// Messages
	"dieser Weg ist nicht mehr eingerichtet":            "this way is no longer set up",
	"phonehome: Test":                                   "phonehome: test",
	"Das ist eine Testnachricht. Der Weg funktioniert.": "This is a test message. It works.",
	"Pushover antwortet nicht":                          "Pushover does not answer",
	"Pushover lehnt ab (%s) %s":                         "Pushover refuses (%s) %s",
	"Mail":                                              "Mail",
	"kein Zertifikat in der CA-Datei":                   "no certificate in the CA file",
	"der Server bietet kein STARTTLS an, es wurde nichts gesendet": "the server does not offer STARTTLS, nothing was sent",
	"Einzelheiten stehen in phonehome unter „Auffälliges“.":        "The details are in phonehome under “Unusual”.",
	"Neues Gerät im Netz":                  "New device in the network",
	"%s (%s) im Netz „%s“.":                "%s (%s) in the network “%s”.",
	"Ein Gerät sendet weit mehr als sonst": "A device sends far more than usual",
	"%s: %s in einer Stunde, vor allem an %s. Üblich sind höchstens %s in der Stunde.": "%s: %s in one hour, most of it to %s. Usually it is at most %s an hour.",
	"Ein Gerät umgeht unser DNS":             "A device bypasses our DNS",
	"Ein Gerät spricht mit einem neuen Ziel": "A device talks to a new destination",
}
