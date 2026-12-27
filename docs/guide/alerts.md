# Alerts

**The bell in the header has the number of open alerts.** An alert says what is wrong, since when, and
why. It closes by itself when the cause ends.

![The open alerts of the demo network](pictures/alerts.png)

| Kind of rule | Finds |
|---|---|
| Traffic | More or less than a limit, for a selection of your choice |
| Unusual traffic | Far more than at the same hour of the weeks before |
| Circuit | A line that is nearly full |
| Router | A router that is silent |
| Contact | Traffic with a threat or watched range. Only operators and admins see these |
| Many contacts | A host that tries many others |

Operators and admins make rules under **Alerts, Rules**.

**What flo does not know opens no alert.** When a router is silent, its traffic is not low: it is not
known.

**Nothing leaves the server** until an admin turns on a webhook or syslog under **Alerts, Messages**. The
demo network never sends anything.
