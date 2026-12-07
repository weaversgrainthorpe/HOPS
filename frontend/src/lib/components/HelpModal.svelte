<script lang="ts">
  import { ICON_PARTS_WORDS, ICON_TOTAL_ABOUT } from '$lib/icons/iconCountWords';
  import Icon from '@iconify/svelte';
  import Modal from '$lib/components/shared/Modal.svelte';
  import { ABOUT_BUTTON_WHERE } from '$lib/utils/reportWhere';

  interface Props {
    onClose: () => void;
  }

  let { onClose }: Props = $props();

  const appVersion = __APP_VERSION__;
  let activeTab = $state<'shortcuts' | 'editing' | 'features'>('shortcuts');
</script>

<Modal id="help-modal" title="Help" titleIcon="mdi:help-circle-outline" {onClose}>
    <!-- Stays at the top of the dialog while the help scrolls. -->
    <div class="tabs">
      <button class="tab" class:active={activeTab === 'shortcuts'} onclick={() => activeTab = 'shortcuts'}>
        <Icon icon="mdi:keyboard" width="18" />
        Shortcuts
      </button>
      <button class="tab" class:active={activeTab === 'editing'} onclick={() => activeTab = 'editing'}>
        <Icon icon="mdi:pencil" width="18" />
        Editing
      </button>
      <button class="tab" class:active={activeTab === 'features'} onclick={() => activeTab = 'features'}>
        <Icon icon="mdi:star" width="18" />
        Features
      </button>
    </div>

    <div class="help-body">
      {#if activeTab === 'shortcuts'}
        <div class="help-section">
          <h3>Viewing</h3>
          <p class="section-desc">These work on any dashboard.</p>

          <div class="shortcut-list">
            <div class="shortcut">
              <div class="keys">
                <kbd>/</kbd>
              </div>
              <div class="desc" data-testid="help-search-scope">Search tabs, folders and tiles. On a dashboard, the switch at the top of Search picks <strong>This dashboard</strong> or <strong>All dashboards</strong>. The chips under it, <strong>All</strong>, <strong>Tabs</strong>, <strong>Folders</strong> and <strong>Tiles</strong>, pick what to show. This browser remembers both choices.</div>
            </div>
            <div class="shortcut" data-testid="help-search-locate">
              <div class="keys">
                Click or <kbd>Shift</kbd> + <kbd>Enter</kbd>
              </div>
              <div class="desc">In Search: Locate the result (show it on its dashboard). <kbd>Enter</kbd> opens it instead.</div>
            </div>
            <div class="shortcut">
              <div class="keys">
                <kbd>↑</kbd> <kbd>↓</kbd> <kbd>←</kbd> <kbd>→</kbd>
              </div>
              <div class="desc">Move between tiles</div>
            </div>
            <div class="shortcut">
              <div class="keys">
                <kbd>Enter</kbd>
              </div>
              <div class="desc">Open the highlighted tile</div>
            </div>
          </div>
        </div>

        <div class="help-section">
          <h3>Editing</h3>
          <p class="section-desc">These work in edit mode. On a Mac, use Cmd instead of Ctrl.</p>

          <div class="shortcut-list">
            <div class="shortcut">
              <div class="keys">
                <kbd>Ctrl</kbd> + <kbd>S</kbd>
              </div>
              <div class="desc">Save your changes</div>
            </div>
            <div class="shortcut">
              <div class="keys">
                <kbd>Ctrl</kbd> + <kbd>Z</kbd>
              </div>
              <div class="desc">Undo</div>
            </div>
            <div class="shortcut">
              <div class="keys">
                <kbd>Ctrl</kbd> + <kbd>Shift</kbd> + <kbd>Z</kbd> or <kbd>Ctrl</kbd> + <kbd>Y</kbd>
              </div>
              <div class="desc">Redo</div>
            </div>
            <div class="shortcut">
              <div class="keys">
                <kbd>Ctrl</kbd> + <kbd>C</kbd>
              </div>
              <div class="desc">Copy the selected tiles and folders</div>
            </div>
            <div class="shortcut">
              <div class="keys">
                <kbd>Ctrl</kbd> + <kbd>X</kbd>
              </div>
              <div class="desc">Cut the selected tiles and folders</div>
            </div>
            <div class="shortcut">
              <div class="keys">
                <kbd>Ctrl</kbd> + <kbd>V</kbd>
              </div>
              <div class="desc">Paste into the open folder (or the tab)</div>
            </div>
            <div class="shortcut">
              <div class="keys">
                <kbd>Delete</kbd>
              </div>
              <div class="desc">Delete what is selected (asks first)</div>
            </div>
            <div class="shortcut">
              <div class="keys">
                <kbd>Shift</kbd> + <kbd>↑</kbd> <kbd>↓</kbd> <kbd>←</kbd> <kbd>→</kbd>
              </div>
              <div class="desc">Resize the selected open folder</div>
            </div>
            <div class="shortcut">
              <div class="keys">
                <kbd>Alt</kbd> + <kbd>←</kbd> <kbd>→</kbd>
              </div>
              <div class="desc">Move the focused tab left or right</div>
            </div>
            <div class="shortcut">
              <div class="keys">
                <kbd>Escape</kbd>
              </div>
              <div class="desc">Close a dialog, or untick everything (the same as Untick all)</div>
            </div>
            <div class="shortcut">
              <div class="keys">
                <kbd>Ctrl</kbd> + <kbd>Enter</kbd>
              </div>
              <div class="desc">Save and close a dialog</div>
            </div>
          </div>
        </div>

      {:else if activeTab === 'editing'}
        <div class="help-section">
          <h3>Edit mode</h3>
          <p class="section-desc">Click the pencil in the top bar to start editing. Your changes are a draft until you click Save in the toolbar at the bottom of the screen.</p>

          <div class="feature-list">
            <div class="feature">
              <Icon icon="mdi:drag" width="24" />
              <div>
                <strong>Drag & Drop</strong>
                <p>Drag tiles and folders anywhere: into folders, out of them, or onto another tab's name. Hold a tile over another tile to make a folder of the two. Drag tabs to reorder them.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:plus" width="24" />
              <div>
                <strong>Add tiles, folders and tabs</strong>
                <p>Use Add tile, Add folder and Add tab in the toolbar, or right-click inside a folder or tab.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:pencil" width="24" />
              <div>
                <strong>Edit tiles, folders and tabs</strong>
                <p>Click a tile's or folder's pencil, double-click it, or right-click it and choose Edit… from its menu.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:folder-move" width="24" />
              <div>
                <strong>Move or copy</strong>
                <p>Right-click › Move or copy to… sends tiles and folders to any dashboard, tab or folder.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:trash-can" width="24" />
              <div>
                <strong>Delete</strong>
                <p>Delete tabs, folders, or tiles from their menu (right-click) or with the Delete key.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:content-copy" width="24" />
              <div>
                <strong>Copy/paste tiles</strong>
                <p>Select tiles or folders and use Ctrl+C/V to copy them into another folder, tab or dashboard.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:checkbox-marked-circle-outline" width="24" />
              <div>
                <strong>Tick several at once</strong>
                <p>Tick tiles, folders or tabs with their tick boxes (or Ctrl-click them), then use the row that appears in the editing bar at the bottom, above its usual buttons: Delete, Make a folder, Move or copy to…, Size ▾ and Status checks ▾. A ticked folder takes everything in it along, so what is inside shows no tick of its own. Press Esc, or Untick all (Esc), to untick everything.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:arrow-collapse-all" width="24" />
              <div>
                <strong>Fit to contents</strong>
                <p>Right-click an open folder on a tab and choose Fit to contents to make it just big enough for what is in it. (A folder inside a folder already takes the size of its contents when it is open.)</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:sort" width="24" />
              <div>
                <strong>Tab order</strong>
                <p>Right-click a tab and choose Tab order…, or use the Tab order button on the dashboard's row in Settings › Dashboards. Either opens a dialog with a list for big moves: tick tabs and move them to the top, the bottom or a place you choose. In edit mode, its Save is one change you can Undo; in Settings it saves straight away.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:account-lock-outline" width="24" />
              <div>
                <strong>One browser edits at a time</strong>
                <p>While one browser edits a dashboard, another sees that it is being edited, so nobody overwrites anyone. If an edit was left open somewhere, Take over editing ends it (it asks first).</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:undo" width="24" />
              <div>
                <strong>Undo, save and discard</strong>
                <p>Undo and Redo step through your changes one at a time. Save stores them; Discard throws away everything since the last save. Leaving edit mode with unsaved changes asks first.</p>
              </div>
            </div>
          </div>
        </div>

        <div class="help-section">
          <h3>Customisation options</h3>

          <div class="feature-list">
            <div class="feature">
              <Icon icon="mdi:palette" width="24" />
              <div>
                <strong>Colours</strong>
                <p>Set your own colours for tabs, folders and tiles.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:opacity" width="24" />
              <div>
                <strong>Opacity</strong>
                <p>Adjust transparency of tabs, folders, and tiles. A tile's background, text and icon each have their own.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:resize" width="24" />
              <div>
                <strong>Tile sizes</strong>
                <p>Slide between Small, Small+, Medium, Medium+ and Large. Inside a folder, tiles keep their own size, or all show at the folder's Contents size when its tiles are set to all the same size.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:folder-multiple" width="24" />
              <div>
                <strong>Folders</strong>
                <p>Folders can hold tiles and other folders. Pick a Look (Rounded, a simple tab or a folder style), put its tab on the left, centre or right, and choose whether it starts open or minimised (Starts), the same for everyone. Opening or minimising a folder while you look lasts for that visit only. A full folder shows its contents a page at a time.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:animation-play" width="24" />
              <div>
                <strong>Animations</strong>
                <p>Tiles flying into folders, spinners while a script runs, and pages gliding to a section. Choose On, Always or Off in Settings › Global settings › Look &amp; motion › Animations. It applies to everyone.</p>
              </div>
            </div>
          </div>
        </div>

      {:else if activeTab === 'features'}
        <div class="help-section">
          <h3>Background options</h3>

          <div class="feature-list">
            <div class="feature">
              <Icon icon="mdi:image" width="24" />
              <div>
                <strong>Single image</strong>
                <p>Pick a background from the built-in gallery or upload your own. A background can go behind the whole dashboard, behind one tab, or inside one folder.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:view-carousel" width="24" />
              <div>
                <strong>Slideshow</strong>
                <p>Create rotating background slideshows with multiple images.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:movie" width="24" />
              <div>
                <strong>Transitions</strong>
                <p>Choose from crossfade, slide, zoom, blur, flip, Ken Burns, random, and more.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:upload" width="24" />
              <div>
                <strong>Upload backgrounds</strong>
                <p>Upload your own backgrounds (JPEG, PNG, GIF, WebP) for dashboards, tabs and folders, or add one by its web address with From address: HOPS fetches it once and keeps its own copy. A background that comes as a web address on another site (in an imported file, a restored backup, or from an older HOPS) is copied into HOPS by HOPS itself, once, when that data arrives; one it couldn't copy is removed (the place shows what's behind it) and listed with why on Settings › Database › Removed pictures. HOPS never tries again by itself: copy it in with From address to use it. Settings › Backgrounds lists every background, with where each is used and your own categories.</p>
              </div>
            </div>
          </div>
        </div>

        <div class="help-section">
          <h3>Tile features</h3>

          <div class="feature-list">
            <div class="feature">
              <Icon icon="mdi:console" width="24" />
              <div>
                <strong>Tile types</strong>
                <p>A Link opens an address. An SSH tile opens your computer's SSH app. An SSH script tile runs a script on one of your computers and shows what it prints. A Note is text only, with no link.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:script-text-play-outline" width="24" />
              <div>
                <strong>SSH script tiles and HOPS helpers</strong>
                <p>In Settings › HOPS helpers, click Add a computer and run the one line it gives you on that computer. Its scripts are the files in its HOPS actions folder. Make an SSH script tile, choose the computer and the script, and click the tile to run it; the tile shows whether its computer is connected. HOPS holds no SSH keys or passwords. A new script tile can be run only by someone signed in, unless you choose Anyone who can see this dashboard under Who can run it.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:link-variant" width="24" />
              <div>
                <strong>When clicked, open</strong>
                <p>Open links in a new tab, in this tab, inside HOPS over the dashboard, or ask each time.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:home-switch-outline" width="24" />
              <div>
                <strong>Home & away addresses</strong>
                <p>Give a tile an Away address (for example through a VPN) and a Home / Away button appears in the top bar. Each browser chooses which address its tiles open.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:heart-pulse" width="24" />
              <div>
                <strong>Status checks</strong>
                <p>Turn a tile's status check On and it shows a badge: Online (with the response time), Offline or Answering with an error. Hover over the badge to see why. New tiles start Off. Dashboards, tabs and folders can turn status checks Off for every tile inside them, and Settings › Global settings › Status checks can turn them Off everywhere; one level set to Off stops every check beneath it. Settings › Dashboards › Blocked status checks lists tiles that are On but stopped that way. A tile's own rules (how long to wait, which answers count as up, and text the page must contain) are in its dialog under Status check.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:apps" width="24" />
              <div>
                <strong>Icons</strong>
                <p>{ICON_TOTAL_ABOUT} icons are built in, and all of them work with no internet: {ICON_PARTS_WORDS}. HOPS keeps every one of them and never fetches an icon from the internet. An icon name you type (such as mdi:server) must be from these sets: names from other icon sets can't be used. Add your own in Settings › Icons: upload one, or use From address (HOPS fetches it once and keeps its own copy). An icon that comes as a web address on another site (in an imported file, a restored backup, or from an older HOPS) is copied into your icons (Uploads) by HOPS itself, once, when that data arrives. If the address is one of the Dashboard Icons that come with HOPS, HOPS uses its own copy. HOPS never shows a picture from another site: one it couldn't copy is removed (it shows HOPS's plain icon) and listed with why and where it was used on Settings › Database › Removed pictures. HOPS never tries again by itself: copy it in with From address to use it. Settings › Icons is one list of your own icons and the built-in ones (the icon picker is the same list): <strong>Source</strong> chooses All icons, Yours, All built-in or one set, each row says what it is (such as <em>Built-in · Material Design</em>), and <strong>Sort by</strong> offers <strong>Best match</strong> while you search. Every app icon is in one of HOPS's categories, chosen from the Dashboard Icons project's own categories or HOPS's list of app names; the rest are in <strong>Other apps</strong>, and an app's light and dark versions go with it. <strong>Category</strong> lists only the categories that have icons in the chosen Source; when that Source is Material Design or Font Awesome, it lists that set's own categories instead. Categories are added, changed and deleted with <strong>Manage categories</strong> on Settings › Icons.</p>
              </div>
            </div>
          </div>
        </div>

        <div class="help-section">
          <h3>In settings</h3>

          <div class="feature-list">
            <div class="feature">
              <Icon icon="mdi:radar" width="24" />
              <div>
                <strong>Network discovery</strong>
                <p>Point HOPS at your home network and let it find what's already running. Tell it which addresses to look at (a range like 192.168.1.1-254, a whole network like 192.168.1.0/24, or single addresses, in any mix), pick how thorough to be, and it comes back with a list of everything it spotted. Tick through what you actually want and HOPS adds them to your dashboard, in sensible folders. Scan again later to see what's new, changed or gone. Open <strong>Settings › Discovery</strong>. It's a head start, not magic — what it finds depends on your network and what's blocking it, so expect a few misses and a few false matches. Nothing lands on your dashboard until you accept it.</p>
                <p>Each thing it finds has a category, and each category becomes a folder when you add its tiles. To add, rename or delete a category, click <strong>Manage categories</strong> on <strong>Settings › Discovery › Detectors</strong>. A category can have its own icon.</p>
                <p>If you also reach your sites by name through your own domain (a reverse proxy, for example), type it in <strong>Your domain</strong> on <strong>Settings › Discovery › New scan</strong>, for example example.com. A scan then uses a machine's link by name when the same app answers there, and each row says what happened.</p>
                <p>A found site that is already a tile on one of your dashboards stays in the list, unticked, marked <strong>Already a tile</strong>. Click the mark to see which tiles use it, and <strong>Locate</strong> to go to one. A site is already on your dashboards when a tile there has the same web address.</p>
                <p><em>Running HOPS in Docker? By default, Docker containers can't "see" the kinds of broadcasts smart TVs, Sonos, and AirPlay use to announce themselves — that's a Docker quirk, not a HOPS one. Port scanning and subdomain lookups still work fine. For full coverage on Linux, run with <code>network_mode: host</code>. The Installation &amp; Deployment Guide has the full picture.</em></p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:bookmark-plus-outline" width="24" />
              <div>
                <strong>Add to HOPS bookmark</strong>
                <p>Drag the Add to HOPS button from Settings › Dashboards › Add to HOPS bookmark to your bookmarks bar. Click it on any service's page and HOPS opens with a new tile filled in; pick where it goes from the tree of your dashboards, tabs and folders.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:sort" width="24" />
              <div>
                <strong>Dashboard order</strong>
                <p>Put your dashboards in order in Settings › Dashboards: use the arrow buttons on a dashboard's row, drag the row by its handle, tick rows (Tick all ticks them all) and move them together, or click Sort by name, then click Save under the list. The top dashboard is the one HOPS opens first, and the dashboard menu in the top bar uses the same order.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:qrcode" width="24" />
              <div>
                <strong>QR codes</strong>
                <p>Generate a scannable QR for any dashboard from Settings › Dashboards — open it on a phone or tablet without typing its address.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:link" width="24" />
              <div>
                <strong>Dead links & duplicates</strong>
                <p>Settings › Dashboards › Dead links lists tiles whose status check has kept failing (for a week, by default); Check all links now tests every link tile once and can turn status checks on for the ones that didn't answer. Duplicates lists tiles that point at the same address and can merge them, showing what it would keep first.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:backup-restore" width="24" />
              <div>
                <strong>Automatic backups</strong>
                <p>HOPS takes a backup when it starts, before each change is saved, and before an upgrade, a restore or a factory reset. Restore or download backups, or add one from a file, in Settings › Backups. A backup never holds the admin password: Restore asks for a new one. A downloaded backup isn't encrypted and holds any password typed into a tile's address, so keep it somewhere private. HOPS keeps every backup you pin, plus your newest N others. N is Number of backups kept: 100 unless you change it in Settings › Global settings › Backups. The pin is on each backup's row. Before every backup HOPS checks its database, and it never backs up a damaged one; Check database, in Settings › Database, runs the full check, checks every backup, and lists what it checked, part by part.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:swap-horizontal" width="24" />
              <div>
                <strong>Import / Export</strong>
                <p>Export one dashboard or all of them; exports carry their uploaded icons and backgrounds. Import from HOPS, Homer, Dashy, or Heimdall configs. A dashboard with a name you already have asks Replace, Keep both or Skip, and anything that can't be brought across is listed.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:text-box-search-outline" width="24" />
              <div>
                <strong>Logs</strong>
                <p>Settings › Logs shows what HOPS has been doing, with Copy, Download text and Download JSON Lines for when you ask for help.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:shape-outline" width="24" />
              <div>
                <strong>Icon and background categories</strong>
                <p>Sort your icons and backgrounds into categories. To add, rename or delete one, click <strong>Manage categories</strong> on <strong>Settings › Icons</strong> or <strong>Settings › Backgrounds</strong>. A category can have its own icon.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:restart" width="24" />
              <div>
                <strong>Restart HOPS</strong>
                <p>The Restart HOPS button is on Settings › Global settings; it says whether everything you saved is now in use. Listen on and Port are checked before they are saved.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:information-outline" width="24" />
              <div>
                <strong>About HOPS</strong>
                <p>About HOPS ({ABOUT_BUTTON_WHERE}) shows this HOPS's version, its data folder, and what the last Check now found out about a newer HOPS on GitHub, and when, with a link to what's new and how to upgrade. A dot on ⓘ (or on ☰, when About HOPS is in its menu) means that check found one. HOPS never checks GitHub by itself: only an admin pressing Check now asks. It sends nothing about you; GitHub sees this server's IP address.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:account-key-outline" width="24" />
              <div>
                <strong>Who can do what</strong>
                <p>Anyone who can reach HOPS can view every dashboard. Changing anything, and running an SSH script tile (unless its admin allows visitors), needs the admin password.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:shield-key" width="24" />
              <div>
                <strong>Security</strong>
                <p>Your password is stored scrambled, never as plain text. Sign-ins are protected so other websites can't act as you. HOPS asks you to change the starting password the first time you sign in. Signing out, or changing the password, signs that browser out. Forgotten the password? Run the HOPS program with <code>reset-password</code> on the computer that runs it (see Forgot password? when signing in).</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:theme-light-dark" width="24" />
              <div>
                <strong>Themes</strong>
                <p>8 presets with dark, light, and auto modes — including gradient themes. Dashboards and Settings both use it. Each browser keeps its own choice.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:format-size" width="24" />
              <div>
                <strong>Text size</strong>
                <p>Make text bigger or smaller with the two A buttons (Decrease text size, Increase text size) in the top bar (on a phone, in its ☰ menu), on dashboards and in Settings alike. Each browser remembers its own size.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:history" width="24" />
              <div>
                <strong>Recently used</strong>
                <p>Turn on Recently used in Theme settings (the sun, moon or half-and-half button in the top bar) for a row of the tiles you open most. It is kept in this browser only.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:page-layout-header" width="24" />
              <div>
                <strong>Tabs at the top</strong>
                <p>On a long dashboard the tabs stay at the top while you scroll, and so does Recently used, except on a short screen (a phone, or a short window), where only the tabs stay. Turn it off in Settings › Global settings › Look & motion › Keep the tabs and Recently used at the top while scrolling.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:calendar-clock" width="24" />
              <div>
                <strong>Dates and times</strong>
                <p>Every date and time in HOPS looks the same way, in one HOPS time zone for everyone, whatever the time zone of the device they are looking on. Choose how in Settings › Global settings › Look & motion › Date and time style: 18 Nov 2026, 14:02 (the default), 18/11/2026 14:02, 2026-11-18 14:02 or Nov 18, 2026, 2:02 PM.</p>
                <p>HOPS takes its time zone from the computer it runs on. To change it, open Settings › Global settings › Time zone, click your time zone on the map under the row (or its hour along the bottom; where the window is too narrow for the map, choose it in the drop-down there), then click Save on the row. The row then says its hour and HOPS's time now there, for example "UTC+1 · 14:02 now", and pointing at an hour on the map shows the time there; if places on that hour differ, tick or untick Change the clock for summer time under the map. A click on your own area keeps its own summer time, and is the way to get it where places on one hour change their clocks on different dates.</p>
              </div>
            </div>
          </div>
        </div>

        <div class="help-section">
          <h3>On mobile</h3>

          <div class="feature-list">
            <div class="feature">
              <Icon icon="mdi:cellphone" width="24" />
              <div>
                <strong>View only on phones</strong>
                <p>On a phone, HOPS shows your dashboards. To change them, use a tablet or computer.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:qrcode-scan" width="24" />
              <div>
                <strong>Quick mobile access</strong>
                <p>Use the QR code feature in Settings › Dashboards to open any dashboard on your phone — without typing its address. Then use your browser's Add to Home Screen to open HOPS from its own icon.</p>
              </div>
            </div>
          </div>
        </div>
      {/if}
    </div>

  {#snippet footer()}
    <span class="version">HOPS v{appVersion}</span>
  {/snippet}
</Modal>

<style>
  .tabs {
    position: sticky;
    top: -1.5rem;
    z-index: 1;
    margin: -1.5rem -1.5rem 1.5rem;
    display: flex;
    gap: 0.25rem;
    padding: 0.75rem 1.5rem;
    border-bottom: 1px solid var(--border);
    background: var(--bg-tertiary);
  }

  .tab {
    display: flex;
    align-items: center;
    gap: 0.375rem;
    padding: 0.5rem 0.75rem;
    background: transparent;
    border: none;
    border-radius: 0.375rem;
    color: var(--text-secondary);
    cursor: pointer;
    font-size: var(--font-small);
    font-weight: 500;
    transition: all 0.2s;
  }

  .tab:hover {
    background: var(--bg-secondary);
    color: var(--text-primary);
  }

  .tab.active {
    background: var(--accent-solid);
    color: var(--on-accent);
  }

  .help-section {
    margin-bottom: 2rem;
  }

  .help-section:last-child {
    margin-bottom: 0;
  }

  .help-section h3 {
    margin: 0 0 0.5rem 0;
    font-size: 1.125rem;
    font-weight: 600;
    color: var(--text-primary);
  }

  .section-desc {
    margin: 0 0 1rem 0;
    color: var(--text-secondary);
    font-size: var(--font-small);
  }

  .shortcut-list {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
  }

  .shortcut {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 0.75rem 1rem;
    background: var(--bg-tertiary);
    border-radius: 0.5rem;
  }

  .keys {
    display: flex;
    align-items: center;
    gap: 0.25rem;
    flex-wrap: wrap;
  }

  kbd {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    padding: 0.25rem 0.5rem;
    background: var(--bg-primary);
    border: 1px solid var(--border);
    border-radius: 0.25rem;
    font-family: var(--font-mono);
    font-size: var(--font-tiny);
    font-weight: 600;
    color: var(--text-primary);
    min-width: 1.5rem;
    box-shadow: 0 1px 2px rgba(0, 0, 0, 0.1);
  }

  .desc {
    color: var(--text-secondary);
    font-size: var(--font-small);
  }

  .feature-list {
    display: flex;
    flex-direction: column;
    gap: 1rem;
  }

  .feature {
    display: flex;
    gap: 1rem;
    align-items: flex-start;
    padding: 0.75rem;
    background: var(--bg-tertiary);
    border-radius: 0.5rem;
  }

  .feature > :global(svg) {
    flex-shrink: 0;
    color: var(--accent-text);
  }

  .feature strong {
    display: block;
    margin-bottom: 0.25rem;
    color: var(--text-primary);
  }

  .feature p {
    margin: 0;
    font-size: var(--font-small);
    color: var(--text-secondary);
    line-height: 1.4;
  }

  .version {
    margin-right: auto;
    font-size: var(--font-tiny);
    color: var(--text-secondary);
  }

  /* .btn-primary styles are defined globally in app.css */

  @media (max-width: 480px) {
    .tabs {
      overflow-x: auto;
      -webkit-overflow-scrolling: touch;
    }

    .shortcut {
      flex-direction: column;
      align-items: flex-start;
      gap: 0.5rem;
    }
  }
</style>
