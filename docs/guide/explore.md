# Explore

**Explore answers one question: what uses the network, and who?** The headline is the answer for what
you selected. The charts below say more about the same traffic.

![Explore with the whole demo network](pictures/explore.png)

## Find who is behind a peak

1. Choose a period at the top, or drag over the peak in the chart.
2. Click the application that is large there. All charts now show only that.
3. Click the busiest site, then the busiest host.
4. Open **Conversations**. It says with whom, how much, and which routers saw it.

**Back** takes one step back. **Clear all** begins again.

## See what crosses a data center

Open **Sankey** in Explore, and choose **Data center on the way** as the middle. Each stream goes from a site
through its data center. Below stands **The data center on the way**, for each site. What crosses two of them
stands in both, so never add these up. In a terminal: `sudo flo top data-centers`.

## Search

Type in the box at the top:

| Type | To see |
|---|---|
| `S03` | One site |
| `198.18.3.16` | One address |
| `198.18.3.0/24` | A range |
| `app:backup` | One application |
| `-app:backup` | All but that one |
| `>1GB`, `<10KB` | On Conversations: those of this size |
| `>1h`, `<5s` | On Conversations: those that lasted so long |

**Each further term narrows.** `S03 S05` is only the traffic between the two sites. **A comma adds up:**
`site:S03,S05 app:web-browsing` is the web traffic of both.

## Read the charts

- **Inbound is above the line, and outbound below.** A solid bar is in, and a striped one is out.
- **A gray hatch is missing data.** It is never zero. The note above the charts says which router was
  silent.
- **A color belongs to an application** on every page.
- **Each chart has a menu.** It gives the numbers, a file and a picture, and mostly a place on a dashboard.

## Compare two periods

**Compare** puts two periods side by side: the one before, the same hours yesterday or last week, or
any other. A change is not sure when less than 99% of one of the two periods is covered. The page then
says so.

![What changed since the day before](pictures/compare.png)

## Share what you see

**Share** makes a short link to your selection and your period. The link itself shows no address.
**Whoever opens it signs in first, and then sees what you selected,** also the address of a host.
