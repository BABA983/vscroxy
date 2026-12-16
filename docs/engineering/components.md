# UIKit action rows

Use an action row when one field or label can give up space and the controls
beside it must stay usable. Both rows fill their parent, centre the children
vertically and keep the trailing group at its natural width. They add no
background, border or padding.

| Leading content | Component | Examples |
| --- | --- | --- |
| Editable value | `InputActionRow(value, configure, actions)` | Cookies domain field, Map Local file and folder picker |
| One line of text | `TextActionRow(gap, text, actions)` | Cookie domain and count, deletion notice with Undo, rule filter and bulk selection |

Configure the existing `Input` in place. Set the accessible label, placeholder,
focus and change handler there. The input scrolls as you edit. The text builder
returns one role such as `BodyStrong` or `Caption`; MyGo adds an ellipsis when
it runs out of room. The underlying value stays intact.

Build the trailing controls directly in `actions`, in reading order. Put the
disabled condition on the relevant control. The input row uses `SpaceM`;
the text row takes a spacing token such as `SpaceS` for a compact notice.
The same gap separates adjacent actions. Leave enough room for all actions
in the longest supported translation. Use a separate line for messages that
must be read in full, especially validation errors.

In **Gallery → Components → Action rows**, edit the long path to compare the
same value at 540 and 280 points. `TestActionRowsReserveActions` resizes the
rows while checking button bounds, typing and clicks.
