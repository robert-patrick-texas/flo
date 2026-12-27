# Definitions

**The definitions say what your words mean.** Everybody can look at them. Operators and admins change
them, and only admins change organizations.

![The labels of the demo network](pictures/labels.png)

| Page | Says | A change counts for |
|---|---|---|
| Labels | Which ranges have a name such as Contractors | Past and new flows |
| Groups | What Enterprise or Internet includes and leaves out | Past and new flows |
| Applications | Which rule makes a flow Backup or Web browsing | New flows. An admin can count the stored ones again |
| Tags | A mark on flows, such as Migration | New flows |
| Organizations | Which part of the company an address belongs to | Past and new flows |

**See the effect before you save.** **Check** says what the change does to the numbers, and saves nothing.

**Look up an address** on the page Labels. It lists each range that holds the address, who said it, and
which one wins: the smallest.

**Disable before you delete.** Before a change, flo names what uses the thing: groups, applications, tags, alert
rules and dashboards. An admin can delete it only when nothing on that list uses it. **flo does not name shared
links, investigations, or the words of a search that a dashboard keeps.** So disable the thing first, and delete
it when nobody missed it.
