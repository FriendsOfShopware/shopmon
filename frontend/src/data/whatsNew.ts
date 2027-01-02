import type { RouteLocationRaw } from "vue-router";
import type { AppLocale } from "@/i18n";

interface WhatsNewText {
  title: string;
  /** One or two sentences: what people can do now, and where. */
  text: string;
}

export interface WhatsNewEntry {
  /** Never change or reuse an id: browsers store the newest one they have seen. */
  id: string;
  /** Day it was merged, YYYY-MM-DD. */
  date: string;
  /** Page where people can try it, if there is a single one. */
  to?: RouteLocationRaw;
  content: Record<AppLocale, WhatsNewText>;
}

// Newest first: add new entries at the top. Only list what people using Shopmon
// notice, not refactorings or internal hardening.
export const whatsNewEntries: [WhatsNewEntry, ...WhatsNewEntry[]] = [
  {
    id: "2027-01-advisory-updates",
    date: "2027-01-02",
    to: { name: "account.advisories.list" },
    content: {
      en: {
        title: "Security advisories, sorted by update",
        text: "The Security Advisories page now lists the updates your shops need instead of every single advisory: what can't wait, what can come with your next update, and what the Shopware security plugin already fixes. Open an update to see its shops and the advisories it closes. Suppressed advisories are now called accepted.",
      },
      de: {
        title: "Sicherheitsmeldungen nach Updates sortiert",
        text: "Die Seite Sicherheitsmeldungen zeigt jetzt statt jeder einzelnen Meldung die Updates, die Ihre Shops brauchen: was nicht warten kann, was mit dem nächsten Update kommen darf und was das Shopware-Sicherheits-Plugin bereits behebt. Klappen Sie ein Update auf, um die Shops und die geschlossenen Meldungen zu sehen. Unterdrückte Meldungen heißen jetzt akzeptiert.",
      },
    },
  },
  {
    id: "2027-01-new-problems",
    date: "2027-01-02",
    content: {
      en: {
        title: "Hear about new problems on a red shop",
        text: "When another check turns red on a shop that is already red, you now get a notification that names the new problem and how many others are still open. It also shows up in the shop's status history.",
      },
      de: {
        title: "Neue Probleme bei roten Shops erfahren",
        text: "Wenn bei einem bereits roten Shop eine weitere Prüfung rot wird, erhalten Sie jetzt eine Benachrichtigung mit dem neuen Problem und der Anzahl der weiteren offenen. Sie finden es auch im Statusverlauf des Shops.",
      },
    },
  },
  {
    id: "2027-01-calmer-advisories",
    date: "2027-01-01",
    to: { name: "account.settings" },
    content: {
      en: {
        title: "Fewer security alerts, one weekly summary",
        text: "Shopmon now alerts right away only for critical advisories and for high ones in Shopware itself, in one message for all shops. Only these turn a shop red. Everything else comes as a list of updates on Monday. You can still get every advisory right away in the notification settings.",
      },
      de: {
        title: "Weniger Sicherheitsmeldungen, eine wöchentliche Übersicht",
        text: "Shopmon benachrichtigt jetzt nur noch bei kritischen Sicherheitsmeldungen und bei hohen in Shopware selbst sofort, in einer Nachricht für alle Shops. Nur diese färben einen Shop rot. Alles andere kommt montags als Liste von Updates. In den Benachrichtigungseinstellungen können Sie weiterhin jede Meldung sofort erhalten.",
      },
    },
  },
  {
    id: "2027-01-uptime-blocked",
    date: "2027-01-01",
    content: {
      en: {
        title: "Blocked checks are no longer outages",
        text: "When a firewall or rate limit answers Shopmon's check with 401, 403 or 429, the shop no longer counts as down. After three such answers in a row, the environment's Needs attention list shows a yellow check that says which user agent to allow, and the Uptime page under Health shows the checks as blocked.",
      },
      de: {
        title: "Blockierte Prüfungen sind kein Ausfall mehr",
        text: "Wenn eine Firewall oder ein Rate-Limit die Prüfung von Shopmon mit 401, 403 oder 429 beantwortet, gilt der Shop nicht mehr als ausgefallen. Nach drei solchen Antworten in Folge zeigt die Liste „Handlungsbedarf“ der Umgebung einen gelben Check, welchen User-Agent Sie freigeben müssen, und die Uptime-Seite unter Zustand zeigt die Prüfungen als blockiert.",
      },
    },
  },
  {
    id: "2027-01-uptime-settings",
    date: "2027-01-01",
    content: {
      en: {
        title: "Check shops every minute and plan maintenance",
        text: "On a shop's Uptime page you can now check the shop as often as every minute and plan maintenance windows. During a window, failed checks don't count as downtime and no outage alert is sent.",
      },
      de: {
        title: "Shops jede Minute prüfen und Wartung planen",
        text: "Auf der Uptime-Seite eines Shops können Sie den Shop jetzt bis zu jede Minute prüfen lassen und Wartungsfenster planen. Während eines Fensters zählen fehlgeschlagene Prüfungen nicht als Ausfall, und es wird keine Ausfallmeldung verschickt.",
      },
    },
  },
  {
    id: "2027-01-uptime-history",
    date: "2027-01-01",
    content: {
      en: {
        title: "See how reliable a shop has been",
        text: "Open a shop and choose Uptime to see its availability over the last 90 days, the response time of the last 24 hours and every outage with its cause.",
      },
      de: {
        title: "Sehen, wie zuverlässig ein Shop war",
        text: "Öffnen Sie einen Shop und wählen Sie Uptime, um die Verfügbarkeit der letzten 90 Tage, die Antwortzeit der letzten 24 Stunden und jeden Ausfall mit seiner Ursache zu sehen.",
      },
    },
  },
  {
    id: "2027-01-dashboard-to-do",
    date: "2027-01-01",
    to: { name: "account.dashboard" },
    content: {
      en: {
        title: "See what to fix today",
        text: "The dashboard now lists what to do across all your shops, most urgent first. Open an item to see why it matters and how to fix it. Owners and admins can also add dashboards of their own, for example one per customer.",
      },
      de: {
        title: "Sehen, was heute zu tun ist",
        text: "Das Dashboard listet jetzt auf, was in allen Shops zu tun ist, das Dringendste zuerst. Öffnen Sie einen Eintrag, um zu sehen, warum er wichtig ist und wie Sie ihn beheben. Inhaber und Admins können außerdem eigene Dashboards anlegen, zum Beispiel eins pro Kunde.",
      },
    },
  },
  {
    id: "2027-01-connect-froshtools",
    date: "2027-01-01",
    to: { name: "account.shop.list" },
    content: {
      en: {
        title: "Connect shops with FroshTools",
        text: "Create a setup code in the Shopmon tab of FroshTools and paste it when you add a shop. FroshTools takes over from the FroshShopmon plugin, and connected shops keep working.",
      },
      de: {
        title: "Shops mit FroshTools verbinden",
        text: "Erzeugen Sie im Tab Shopmon von FroshTools einen Einrichtungscode und fügen Sie ihn beim Anlegen eines Shops ein. FroshTools löst das Plugin FroshShopmon ab, verbundene Shops funktionieren weiter.",
      },
    },
  },
  {
    id: "2027-01-uptime-alerts",
    date: "2027-01-01",
    to: { name: "account.settings" },
    content: {
      en: {
        title: "Know when a shop is down",
        text: "Shopmon now checks every few minutes whether your shops answer. A shop that is down turns red, and you hear about it when it goes down and when it is back. Choose how in your settings.",
      },
      de: {
        title: "Erfahren, wenn ein Shop ausfällt",
        text: "Shopmon prüft jetzt alle paar Minuten, ob Ihre Shops antworten. Ein ausgefallener Shop wird rot, und Sie werden beim Ausfall und bei der Rückkehr benachrichtigt. Wie, legen Sie in den Einstellungen fest.",
      },
    },
  },
  {
    id: "2026-12-dashboard",
    date: "2026-12-31",
    to: { name: "account.dashboard" },
    content: {
      en: {
        title: "A dashboard that shows what needs work",
        text: "Open problems and security advisories from all your shops are now in one place.",
      },
      de: {
        title: "Ein Dashboard, das zeigt, wo es hakt",
        text: "Offene Probleme und Sicherheitsmeldungen aus allen Shops stehen jetzt an einer Stelle.",
      },
    },
  },
  {
    id: "2026-12-logs",
    date: "2026-12-31",
    content: {
      en: {
        title: "Read shop logs in Shopmon",
        text: "Open a shop and choose Logs to read and filter its log files. They come live from the shop through FroshTools and are not stored. Only owners and admins can see them.",
      },
      de: {
        title: "Shop-Logs in Shopmon lesen",
        text: "Öffnen Sie einen Shop und wählen Sie Logs, um seine Logdateien zu lesen und zu filtern. Sie kommen live über FroshTools aus dem Shop und werden nicht gespeichert. Nur Inhaber und Admins können sie sehen.",
      },
    },
  },
  {
    id: "2026-12-environment-menu",
    date: "2026-12-31",
    content: {
      en: {
        title: "Shop pages are easier to navigate",
        text: "The long row of tabs is now a grouped side menu, and the overview lists every open problem of the shop.",
      },
      de: {
        title: "Shop-Seiten sind übersichtlicher",
        text: "Aus der langen Reihe von Tabs ist ein gruppiertes Seitenmenü geworden, und die Übersicht listet jedes offene Problem des Shops auf.",
      },
    },
  },
  {
    id: "2026-12-ai-bots",
    date: "2026-12-31",
    content: {
      en: {
        title: "See whether AI assistants can reach your shop",
        text: "A new check warns you when your hoster or firewall blocks AI crawlers and assistants such as ChatGPT, Claude or Perplexity.",
      },
      de: {
        title: "Sehen, ob KI-Assistenten Ihren Shop erreichen",
        text: "Eine neue Prüfung warnt Sie, wenn Ihr Hoster oder Ihre Firewall KI-Crawler und Assistenten wie ChatGPT, Claude oder Perplexity blockiert.",
      },
    },
  },
  {
    id: "2026-12-roles",
    date: "2026-12-31",
    to: { name: "account.organizations.detail" },
    content: {
      en: {
        title: "Only owners and admins can delete shops",
        text: "Deleting shops and changing their credentials, API keys or packages tokens now needs the owner or admin role. Other members can still view and refresh shops.",
      },
      de: {
        title: "Nur Inhaber und Admins können Shops löschen",
        text: "Shops löschen und ihre Zugangsdaten, API-Schlüssel oder Packages-Tokens ändern erfordert jetzt die Rolle Inhaber oder Admin. Andere Mitglieder können Shops weiterhin ansehen und aktualisieren.",
      },
    },
  },
  {
    id: "2026-12-certificates",
    date: "2026-12-20",
    content: {
      en: {
        title: "A warning before HTTPS certificates expire",
        text: "You get a notification when a shop's certificate has less than 7 days left.",
      },
      de: {
        title: "Warnung, bevor HTTPS-Zertifikate ablaufen",
        text: "Sie erhalten eine Benachrichtigung, wenn das Zertifikat eines Shops weniger als 7 Tage gültig ist.",
      },
    },
  },
  {
    id: "2026-11-destinations",
    date: "2026-11-29",
    to: { name: "account.organizations.detail" },
    content: {
      en: {
        title: "Alerts in Slack, Teams, Discord and more",
        text: "Send alerts to Slack, Microsoft Teams, Discord, Telegram or Gotify, for the whole organization or for a single shop.",
      },
      de: {
        title: "Meldungen in Slack, Teams, Discord und mehr",
        text: "Senden Sie Meldungen an Slack, Microsoft Teams, Discord, Telegram oder Gotify, für die ganze Organisation oder für einen einzelnen Shop.",
      },
    },
  },
  {
    id: "2026-11-accounts",
    date: "2026-11-05",
    content: {
      en: {
        title: "Spot suspicious accounts in your shop",
        text: "Shopmon tells you when a shop gets a new administrator or an integration gains admin rights. Review and confirm the changes under Accounts on the shop's page.",
      },
      de: {
        title: "Verdächtige Konten im Shop erkennen",
        text: "Shopmon meldet, wenn ein Shop einen neuen Administrator bekommt oder eine Integration Adminrechte erhält. Prüfen und bestätigen Sie die Änderungen unter Konten auf der Seite des Shops.",
      },
    },
  },
  {
    id: "2026-08-advisories",
    date: "2026-08-15",
    to: { name: "account.advisories.list" },
    content: {
      en: {
        title: "Security advisories for your shops",
        text: "Browse known vulnerabilities in Shopware and its packages, and see which of your shops are affected.",
      },
      de: {
        title: "Sicherheitsmeldungen für Ihre Shops",
        text: "Durchsuchen Sie bekannte Sicherheitslücken in Shopware und seinen Paketen und sehen Sie, welche Ihrer Shops betroffen sind.",
      },
    },
  },
  {
    id: "2026-03-packages-mirror",
    date: "2026-03-01",
    to: { name: "account.shop.list" },
    content: {
      en: {
        title: "Faster Shopware store packages",
        text: "Composer installs store packages through the Shopmon packages mirror in about 80 ms instead of 6 s. Edit a shop and add its store token to use it.",
      },
      de: {
        title: "Schnellere Shopware-Store-Pakete",
        text: "Composer installiert Store-Pakete über den Shopmon Packages Mirror in etwa 80 ms statt 6 s. Bearbeiten Sie einen Shop und fügen Sie seinen Store-Token hinzu, um ihn zu nutzen.",
      },
    },
  },
];
