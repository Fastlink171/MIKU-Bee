MIKU BEE, a macro app for Bee Swarm Simulator

It looks at the screen and presses keys like you would. It does not inject
anything into Roblox or read its memory.

FIRST RUN
 1. Set Windows display scale to 100% and restart Roblox.
 2. Use the Roblox app from roblox.com, not the Microsoft Store one.
    Turn Shift Lock off. Don't run Roblox or MIKU Bee as administrator.
 3. Open Bee Swarm, claim a hive and stand on it.
 4. Open MIKU Bee > Settings. Enter your walk speed (no buffs), hive slot
    and sprinkler.
 5. Home > Check my setup. Fix anything it lists.
 6. Fields > Test on Sunflower. If that passes, tick your fields and Start.

KEYS   F6 start, F8 stop. Change them in Settings > Hotkeys

UPDATES
 The app checks GitHub when it opens. When there's a new version, an Update
 button shows up. One press downloads it, checks it and reopens the app.
 Settings, learned results and your picture stay as they are.

PICTURE
 background.png next to the app is the background. Swap that file, or use
 App > Change picture.

SECOND DESKTOP WINDOW (REMOTE DESKTOP)
 Run Roblox and MIKU Bee both inside that window. You can cover it with other
 windows, but don't minimize it, or the screen inside goes black.

IF IT MISSES A FIELD
 Home > Problem pictures shows what it saw. You can fix a route yourself:
 copy its file from source\assets\routes into a folder called "routes" in
 the app folder (App > Open app folder) and edit the numbers.
 "walk 9 s+d" means 9 tiles, holding S and D.

BUILDING IT YOURSELF
 Install Go from go.dev, open a terminal in the source folder and run:
   go build -ldflags "-H windowsgui" -o MIKU-Bee.exe .

CREDIT AND LICENSE
 Bug respawn times and drops come from the Bee Swarm Simulator Wiki
 (bee-swarm-simulator.fandom.com, CC BY-SA). Quest lists, the field routes,
 small reference images and screen positions come from
 Natro Macro (github.com/NatroTeam/NatroMacro), GPL-3.0. MIKU Bee is a
 separate program under the same license, see LICENSE.txt. Not affiliated
 with Natro Team, Onett or Roblox.

 The title font is Milonga by Impallari Type, see FONT-LICENSE.txt.
