<script lang="ts">
  import { ICON_TOTAL_ABOUT } from '#lib/icons/iconCountWords.ts';
  import Icon from '@iconify/svelte';
  import Modal from '#lib/components/shared/Modal.svelte';
  import { ABOUT_BUTTON_WHERE } from '#lib/utils/reportWhere.ts';

  interface Props {
    onClose: () => void;
  }

  let { onClose }: Props = $props();

  const appVersion = __APP_VERSION__;
  const SECTIONS = [
    { id: 'shortcuts', label: 'Shortcuts', icon: 'mdi:keyboard' },
    { id: 'editing', label: 'Editing', icon: 'mdi:pencil' },
    { id: 'features', label: 'Features', icon: 'mdi:star' }
  ] as const;
  let activeTab = $state<(typeof SECTIONS)[number]['id']>('shortcuts');

  /** Left and Right move between the sections, as in Edit dashboard. */
  function onTabKey(e: KeyboardEvent, i: number) {
    if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return;
    e.preventDefault();
    const next = SECTIONS[(i + (e.key === 'ArrowRight' ? 1 : SECTIONS.length - 1)) % SECTIONS.length];
    activeTab = next.id;
    document.getElementById(`help-tab-${next.id}`)?.focus();
  }
</script>

<Modal id="help-modal" title="Help" titleIcon="mdi:help-circle-outline" {onClose}>
    <!-- Stays at the top of the dialog while the help scrolls. -->
    <div class="tabs" role="tablist" aria-label="Help sections">
      {#each SECTIONS as s, i (s.id)}
        <button
          type="button"
          role="tab"
          id="help-tab-{s.id}"
          class="tab"
          class:active={activeTab === s.id}
          aria-selected={activeTab === s.id}
          aria-controls="help-panel"
          tabindex={activeTab === s.id ? 0 : -1}
          onclick={() => (activeTab = s.id)}
          onkeydown={(e) => onTabKey(e, i)}
        >
          <Icon icon={s.icon} width="18" />
          {s.label}
        </button>
      {/each}
    </div>

    <div class="help-body" role="tabpanel" id="help-panel" aria-labelledby="help-tab-{activeTab}">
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
              <div class="desc">Paste onto the tab you are looking at. To paste into a folder, right-click it and choose Paste.</div>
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
              <div class="desc">Resize the selected open folder. On a selected note, <kbd>←</kbd> and <kbd>→</kbd> make it narrower or wider.</div>
            </div>
            <div class="shortcut">
              <div class="keys">
                <kbd>Alt</kbd> + <kbd>←</kbd> <kbd>→</kbd>
              </div>
              <div class="desc">Move the focused tab left or right</div>
            </div>
            <div class="shortcut">
              <div class="keys">
                <kbd>Esc</kbd>
              </div>
              <div class="desc">Close a dialog, or untick everything (the same as Untick all)</div>
            </div>
            <div class="shortcut">
              <div class="keys">
                <kbd>Ctrl</kbd> + <kbd>Enter</kbd>
              </div>
              <div class="desc">Save and close the dashboard's edit dialog or a background dialog. In a tile's, folder's or tab's dialog, press <kbd>Enter</kbd> in the Name field instead.</div>
            </div>
          </div>
        </div>

      {:else if activeTab === 'editing'}
        <div class="help-section">
          <h3>Edit mode</h3>
          <p class="section-desc">Click the pencil in the top bar to start editing; HOPS asks you to sign in first if you haven't. The window must be at least 720 px wide. Your changes are a draft until you click Save in the toolbar at the bottom of the screen. Moving, copying or pasting to another dashboard is saved straight away, so save your other changes first.</p>

          <div class="feature-list">
            <div class="feature">
              <Icon icon="mdi:drag" width="24" />
              <div>
                <strong>Drag and drop</strong>
                <p>Drag tiles and folders anywhere: into folders, out of them, or onto another tab's name. Hold a tile over another tile to make a folder of the two. Drag tabs to reorder them.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:plus" width="24" />
              <div>
                <strong>Add tiles, folders and tabs</strong>
                <p>Use Add tile, Add folder and Add tab in the toolbar, or right-click inside a folder or tab and choose Add tile here or Add folder here.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:pencil" width="24" />
              <div>
                <strong>Edit tiles, folders and tabs</strong>
                <p>Click the pencil of a tile, folder or tab, double-click it, or right-click it and choose Edit… from its menu.</p>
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
                <p>Tick tiles or folders and press Ctrl+C. Ctrl+V pastes them onto the tab you are looking at, on this dashboard or another. To paste into a folder, right-click it and choose Paste.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:checkbox-marked-circle-outline" width="24" />
              <div>
                <strong>Tick several at once</strong>
                <p>Tick tiles, folders or tabs with their tick boxes (or Ctrl-click them), then use the row that appears in the editing bar at the bottom, above its usual buttons: Delete and Move or copy to… for any of them, Duplicate for tabs, and Make a folder, Size ▾ and (if any has a link) Status checks ▾ for tiles and folders. A ticked folder takes everything in it along, so what is inside shows no tick of its own. Press Esc, or Untick all (Esc), to untick everything.</p>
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
                <p>While one browser edits a dashboard, another can't, so nobody overwrites anyone: clicking the pencil there says that it is being edited. If an edit was left open somewhere, Take over editing in that message ends it (it asks first).</p>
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
          <h3>Set up your dashboards</h3>

          <div class="feature-list">
            <div class="feature">
              <Icon icon="mdi:view-dashboard-outline" width="24" />
              <div>
                <strong>Dashboards for different jobs</strong>
                <p>Keep one dashboard for each job (home, media, network…), each at its own address. Add one with <strong>New dashboard</strong> on Settings › Dashboards. Each dashboard's row has buttons to:</p>
                <ul>
                  <li>edit it</li>
                  <li>put its tabs in order</li>
                  <li>duplicate it</li>
                  <li>export it</li>
                  <li>show its QR code</li>
                  <li>open it</li>
                  <li>delete it</li>
                </ul>
                <p>The dashboard at the top of the list is the one HOPS opens first (for visitors, and on a phone, the first one that isn't <strong>Admin only</strong>). To change the order:</p>
                <ul>
                  <li>drag rows by their handle, or use their arrows</li>
                  <li>then click <strong>Save</strong> under the list.</li>
                </ul>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:console" width="24" />
              <div>
                <strong>Kinds of tile</strong>
                <p>When you add or edit a tile, <strong>Tile type</strong> chooses what a click does:</p>
                <ul>
                  <li><strong>Link</strong> opens a web page.</li>
                  <li><strong>SSH</strong> opens your computer's SSH app.</li>
                  <li><strong>Remote script</strong> runs a script on one of your computers and shows what it prints.</li>
                  <li><strong>Note</strong> only shows text, with an icon if you like, in a shape such as a sticky note or a speech bubble.</li>
                </ul>
                <p>Type a Link's <strong>Address</strong> and move on to the next setting: HOPS fills in its name and icon from the page when it can reach it, and never over ones you've chosen.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:link-variant" width="24" />
              <div>
                <strong>Where a link opens</strong>
                <p>In the tile's dialog, <strong>When clicked, open</strong> chooses:</p>
                <ul>
                  <li><strong>In a new tab</strong> keeps your dashboard open behind it.</li>
                  <li><strong>In this tab</strong> replaces it.</li>
                  <li><strong>Inside HOPS</strong> shows the page in a window over the dashboard, handy for a quick look.</li>
                  <li><strong>Ask each time</strong> lets you choose on every click.</li>
                </ul>
                <p>Some sites don't let other pages show them, so <strong>Inside HOPS</strong> shows a blank window for them. Some browsers also show a blank window for a site that uses http:// when you open HOPS with https://. HOPS tells you which:</p>
                <ul>
                  <li>In the tile's dialog: when <strong>Inside HOPS</strong> is chosen, HOPS asks the site and says under <strong>When clicked, open</strong> if it won't open there, or if HOPS couldn't check.</li>
                  <li>In <strong>Check all links now</strong> (Settings › Dashboards › Dead links): tiles set to Inside HOPS whose site won't open there, or that HOPS couldn't check, are listed, with <strong>Locate</strong>.</li>
                  <li>In the Inside HOPS window: if it stays blank, click <strong>Open in a new tab</strong> at its top.</li>
                </ul>
                <p>For a site that won't open inside HOPS, set <strong>When clicked, open</strong> to <strong>In a new tab</strong> or <strong>In this tab</strong>.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:script-text-play-outline" width="24" />
              <div>
                <strong>Run scripts on your own computers</strong>
                <p>A remote script tile runs a script on one of your computers with a click, for example to restart a service. To set one up:</p>
                <ul>
                  <li>In Settings › HOPS helpers, click <strong>Add a computer</strong> and run the one command it gives you on that computer.</li>
                  <li>Put your scripts in its HOPS actions folder.</li>
                  <li>Add a remote script tile and choose the computer and the script.</li>
                </ul>
                <p>In the tile's dialog you can choose:</p>
                <ul>
                  <li>to be asked before it runs</li>
                  <li>to see what it prints</li>
                  <li>to stop it after a set time.</li>
                </ul>
                <p>HOPS holds no SSH keys or passwords.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:bookmark-plus-outline" width="24" />
              <div>
                <strong>Add tiles quickly</strong>
                <ul>
                  <li><strong>Discovery</strong> finds what's running on your home network (see Find things to add, below).</li>
                  <li><strong>Add to HOPS bookmark</strong>: drag the button from Settings › Dashboards › Add to HOPS bookmark to the bookmarks bar of a browser on your computer. On a tool's page, click the bookmark: HOPS opens with a new tile already filled in, and you choose where it goes. It's the quickest way to add things Discovery can't find. Some sites block bookmarks like this, and nothing happens: use Add tile for those.</li>
                  <li><strong>Import</strong> brings in dashboards from another HOPS or from Homer, Dashy or Heimdall (see Keep your work safe, below).</li>
                </ul>
              </div>
            </div>
          </div>
        </div>

        <div class="help-section">
          <h3>Find things to add</h3>

          <div class="feature-list">
            <div class="feature">
              <Icon icon="mdi:radar" width="24" />
              <div>
                <strong>Scan your network (Discovery)</strong>
                <p>Let HOPS find the web apps, NAS drives, printers and other devices already on your network, so you don't type them in one by one:</p>
                <ul>
                  <li>On Settings › Discovery, click <strong>New scan</strong>.</li>
                  <li>Type the addresses to look at on your home network (for example 192.168.1.1-254; HOPS doesn't scan the internet), choose how thorough, and click <strong>Start scan</strong>. The results fill in on Settings › Discovery, and you can leave the page while it runs.</li>
                  <li>Tick what you want in the results and click <strong>Add … to dashboard</strong>; each kind of thing gets its own folder, unless you choose one folder for them all.</li>
                </ul>
                <p>If one computer can't reach HOPS after a scan but others can, its security software has probably blocked the HOPS server, taking the scan for an attack. In that software, allow the HOPS server's address. To leave a computer out of a scan, add its address with ! in front, such as !192.168.1.50.</p>
                <p>Nothing is added until you click <strong>Add … to dashboard</strong>. HOPS ticks the results it is surest of: untick any you don't want. It's a head start, not a full list: expect a few misses and a few wrong guesses.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:tune" width="24" />
              <div>
                <strong>How thorough a scan should be</strong>
                <ul>
                  <li><strong>Light</strong> (the default) is fast and finds most things.</li>
                  <li><strong>Thorough</strong> also finds services on unusual ports, but is slower and can upset some smart-home devices.</li>
                  <li><strong>Listen only</strong> listens for devices that announce themselves, and asks each address one simple question, which many printers and switches answer. It tries no web ports, so it misses most web apps.</li>
                </ul>
                <p>If HOPS runs in Docker, Listen only finds just the devices that answer its question, unless HOPS's container uses the host's network (on Linux). To set that, see Network Discovery on Docker in Installation &amp; Deployment: the details, on HOPS's GitHub page (About HOPS links to it). Light and Thorough still find most web services either way, but miss devices that only announce themselves.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:file-search-outline" width="24" />
              <div>
                <strong>Already have a list of your sites?</strong>
                <ul>
                  <li>Settings › Discovery › <strong>Sites from a file</strong> checks up to 1,000 addresses from a file you already have (any more are listed under Not checked), such as exported browser bookmarks (only each bookmark's address is read; one HOPS can't check is listed by its name) or your reverse proxy's settings, the same way a scan does: sites on your home network and on the internet. HOPS reads each page's name and icon (the icon is saved in HOPS only when you add the site), except from an internet site whose security certificate isn't valid: its row is named by its address and says so. Each address that answers with a page is a result of its own; addresses that open the same page share one. Words that only look like a site's name (a setting's name such as server.port, a blocked name in a hosts file) aren't read, and an address on a port that is never a web page (such as nas.lan:22) isn't checked. An address that means the computer the file was written on (such as 127.0.0.1 or localhost) is never opened, and a site turned off in your proxy's settings isn't checked: each is listed under Not checked, with why. Choose the file, then click <strong>Check file</strong>; the results show on Settings › Discovery.</li>
                  <li>If you also open your sites by name through your own domain, type it in <strong>Your domain</strong> on the New scan page. A result then uses its name there instead of its bare address when HOPS finds the same app at both; the others keep their address.</li>
                </ul>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:refresh" width="24" />
              <div>
                <strong>Scan again later</strong>
                <ul>
                  <li>Settings › Discovery keeps your latest scan or file check, so you can pick from it later. A new scan or check replaces it, and <strong>Clear</strong> at the top of the page empties it.</li>
                  <li>Click <strong>Re-scan</strong>, beside the scan's line on Settings › Discovery, to run the same scan again, or <strong>Edit &amp; re-scan</strong> to change it first.</li>
                  <li>A result whose address, as HOPS found it, a tile already has (capitals in the site's name, the usual port, a final / and the part after ? don't count) is marked <strong>Added</strong> and can't be added again. One already on your dashboards in another way, such as the address you typed as its Tile address, one of its <strong>Other addresses</strong> or a tile's away link, stays in the list, unticked, marked <strong>Already a tile</strong>, and can still be changed.</li>
                  <li>If HOPS doesn't recognise something of yours, Settings › Discovery › <strong>Diagnostics</strong> lists what it couldn't name, and <strong>Create detector</strong> teaches it.</li>
                </ul>
              </div>
            </div>
          </div>
        </div>

        <div class="help-section">
          <h3>Make it look right</h3>

          <div class="feature-list">
            <div class="feature">
              <Icon icon="mdi:theme-light-dark" width="24" />
              <div>
                <strong>Themes and text size</strong>
                <p>Click <strong>Theme settings</strong> (the sun, moon or half-and-half button in the top bar; on a phone, <strong>Theme</strong> in the ☰ menu) to choose a brightness mode and one of 8 colour themes:</p>
                <ul>
                  <li><strong>Dark</strong></li>
                  <li><strong>Light</strong></li>
                  <li><strong>Auto</strong> follows your device, so it goes dark when the device does.</li>
                </ul>
                <p>The 2 <strong>A</strong> buttons in the top bar make text smaller or bigger (on a phone, they're in the ☰ menu).</p>
                <p>Both are kept in this browser only, so a wall screen and your laptop can each have their own.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:image" width="24" />
              <div>
                <strong>Backgrounds</strong>
                <p>Put a picture, a colour or a slideshow behind a whole dashboard or one tab, or a picture or a slideshow inside one folder:</p>
                <ul>
                  <li>For the dashboard: in edit mode click <strong>Dashboard</strong> in the toolbar, then <strong>Background</strong>.</li>
                  <li>For a tab or folder: in edit mode right-click it, choose its <strong>Edit…</strong>, then <strong>Background…</strong>.</li>
                </ul>
                <p>For the picture:</p>
                <ul>
                  <li>use a built-in background</li>
                  <li>upload your own (JPEG, PNG, GIF or WebP)</li>
                  <li>or add one with <strong>From address</strong>.</li>
                </ul>
                <p>A slideshow changes background as often as you choose, with the transition effect you pick.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:apps" width="24" />
              <div>
                <strong>Your own icons</strong>
                <p>Every tile, folder and tab can have an icon:</p>
                <ul>
                  <li>In its dialog, click the icon to choose from the {ICON_TOTAL_ABOUT.toLowerCase()} built-in ones or your own, or upload one there.</li>
                  <li>To add several of your own at once, use <strong>Upload icons</strong> on Settings › Icons. <strong>From address</strong> there adds one from a web address.</li>
                </ul>
                <p>All icons are kept inside HOPS, so they always show, with or without the internet.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:shape-outline" width="24" />
              <div>
                <strong>Find your icons and backgrounds again</strong>
                <p>Settings › Icons and Settings › Backgrounds list every one, built-in and yours, with where each is used, so you can see what a change or a delete will affect. Group your own with <strong>Manage categories</strong> at the top of either page.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:calendar-clock" width="24" />
              <div>
                <strong>Dates, times and time zone</strong>
                <ul>
                  <li>Choose how dates look in Settings › Global settings › Look &amp; motion › <strong>Date and time style</strong>.</li>
                  <li>HOPS shows every time in one time zone, for everyone, whatever device they look on; it starts as the time zone of the computer HOPS runs on.</li>
                  <li>To change it, open Settings › Global settings › <strong>Time zone</strong>, click your area on the map, then click <strong>Save</strong>.</li>
                </ul>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:page-layout-header" width="24" />
              <div>
                <strong>Keep the tabs in view</strong>
                <p>On a long dashboard the tabs, and Recently used, stay at the top while you scroll (on a short screen, only the tabs do). To let them scroll away, untick Settings › Global settings › Look &amp; motion › <strong>Keep the tabs and Recently used at the top while scrolling</strong>.</p>
              </div>
            </div>
          </div>
        </div>

        <div class="help-section">
          <h3>Find and open things fast</h3>

          <div class="feature-list">
            <div class="feature">
              <Icon icon="mdi:magnify" width="24" />
              <div>
                <strong>Search</strong>
                <p>Click <strong>Search</strong> in the top bar, or press <kbd>/</kbd>, to find any tab, folder or tile on this dashboard or all of them:</p>
                <ul>
                  <li><strong>Enter</strong> opens the result.</li>
                  <li><strong>Click</strong> it, or press <strong>Shift+Enter</strong>, to see where it is on its dashboard.</li>
                </ul>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:history" width="24" />
              <div>
                <strong>Recently used</strong>
                <p>Turn on <strong>Recently used</strong> in Theme settings for a row of the tiles you open most, above the tabs. The row shows on a dashboard once you've opened a tile there. It's kept in this browser only; <strong>Clear history</strong> there empties it.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:home-switch-outline" width="24" />
              <div>
                <strong>Home and away addresses</strong>
                <p>If you reach a service differently when you're out (through a VPN or Tailscale, say), give its tile an <strong>Away address</strong>. A <strong>Home / Away</strong> button then appears in the top bar: click it to choose which address this browser's tiles open. Other browsers keep their own choice.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:cellphone" width="24" />
              <div>
                <strong>On a phone</strong>
                <p>Phones show your dashboards; to change them, use a tablet or computer. To open a dashboard on a phone without typing:</p>
                <ul>
                  <li>Click its <strong>Show QR code</strong> button on Settings › Dashboards. Do this with HOPS open by the address other computers use: a code made at localhost opens only on that computer.</li>
                  <li>Scan the code with the phone's camera.</li>
                  <li>Use your browser's <strong>Add to Home Screen</strong> to open it from an icon.</li>
                </ul>
              </div>
            </div>
          </div>
        </div>

        <div class="help-section">
          <h3>Know when something is down</h3>

          <div class="feature-list">
            <div class="feature">
              <Icon icon="mdi:heart-pulse" width="24" />
              <div>
                <strong>Status checks</strong>
                <p>Turn a tile's <strong>Status check</strong> On in its dialog and it shows whether the service is answering:</p>
                <ul>
                  <li><strong>Online</strong></li>
                  <li><strong>Offline</strong></li>
                  <li><strong>Answering with an error</strong></li>
                </ul>
                <p>Point at the dot to see why.</p>
                <p>New tiles start Off:</p>
                <ul>
                  <li>Turn it on for services you care about, and HOPS checks them every few minutes (Settings › Global settings › Status checks › <strong>Check every</strong>). One that keeps failing is checked less often, so it can take up to an hour to show Online after you fix it.</li>
                  <li>Leave it off and HOPS doesn't check that tile, unless you click <strong>Check all links now</strong> (below).</li>
                </ul>
                <p>To stop checks for many tiles at once:</p>
                <ul>
                  <li>For everything in a dashboard, tab or folder, set its own Status checks to Off.</li>
                  <li>Settings › Global settings › Status checks turns them off everywhere.</li>
                </ul>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:link" width="24" />
              <div>
                <strong>Dead links and duplicates</strong>
                <p>On Settings › Dashboards:</p>
                <ul>
                  <li><strong>Dead links</strong> lists tiles whose status check has failed non-stop for a week (you can change how long), so you can fix or delete them.</li>
                  <li><strong>Check all links now</strong>, on the Dead links page, tests every link tile once, even ones without a status check.</li>
                  <li><strong>Duplicates</strong> lists tiles that point at the same address and can merge them into one.</li>
                  <li><strong>Blocked status checks</strong> lists tiles whose check is On but turned off by their dashboard, tab or folder.</li>
                </ul>
              </div>
            </div>
          </div>
        </div>

        <div class="help-section">
          <h3>Keep your work safe</h3>

          <div class="feature-list">
            <div class="feature">
              <Icon icon="mdi:backup-restore" width="24" />
              <div>
                <strong>Backups happen by themselves</strong>
                <p>You have nothing to set up. HOPS takes a backup:</p>
                <ul>
                  <li>when it starts (not after <strong>Restart HOPS</strong>)</li>
                  <li>before each change to your dashboards, icons, backgrounds, detectors or categories (saving a Global setting doesn't make one)</li>
                  <li>when a new version first starts, before it changes anything, and before a restore or a Factory reset.</li>
                </ul>
                <p>On Settings › Backups:</p>
                <ul>
                  <li>A backup's <strong>Restore</strong> button (the circular arrow) puts your dashboards and settings back as they were then, with the icons and backgrounds they used. The list of backups and their pins, <strong>Port HOPS answers on</strong> and <strong>Listen on</strong> stay as they are. It asks you for a new admin password, since backups never hold one; then HOPS restarts, and everyone is signed out.</li>
                  <li>Afterwards, one notice says what the restore did: <strong>Show the report</strong> lists anything to look at, such as a tile whose picture wasn't in the backup (it shows the plain icon), and <strong>Download</strong> saves the report. An upgrade to a new version gives one report the same way.</li>
                  <li>Before a big change, click <strong>Create backup</strong>. That backup starts pinned (the pin on its row), so HOPS keeps it until you unpin or delete it.</li>
                </ul>
                <p>HOPS keeps the newest others up to <strong>Number of backups kept</strong> (100 unless you change it in Settings › Global settings › Backups) and deletes older unpinned ones.</p>
                <p>If an older HOPS left files in its data folder, <strong>Old files HOPS no longer uses</strong>, at the end of Settings › Backups, lists them. HOPS never deletes them by itself: to remove one, click <strong>Delete</strong> (the bin) on its row.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:download" width="24" />
              <div>
                <strong>Keep a copy somewhere else</strong>
                <ul>
                  <li>The <strong>Download</strong> button (the down arrow) on a backup's row saves it as a file.</li>
                  <li>To bring it back, use <strong>Add a backup from a file</strong>, then <strong>Restore</strong>.</li>
                </ul>
                <p>Keep the file somewhere private, away from the HOPS computer: it isn't encrypted and holds any password you typed into a tile's address.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:swap-horizontal" width="24" />
              <div>
                <strong>Backup or export: which one?</strong>
                <ul>
                  <li>Choose a <strong>backup</strong> to keep or move your whole HOPS: every dashboard plus your settings, icons, backgrounds and Discovery.</li>
                  <li>Choose <strong>Export</strong> (Settings › Dashboards: <strong>Export all</strong>, or the export button on one dashboard's row) to share or copy dashboards only; Import adds them beside the dashboards another HOPS already has, without touching its settings. The file isn't encrypted and holds any password or key you typed into a tile's address.</li>
                </ul>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:import" width="24" />
              <div>
                <strong>Bring in dashboards from elsewhere</strong>
                <p>Click <strong>Import</strong> on Settings › Dashboards and choose a HOPS export, or a Homer, Dashy or Heimdall file. If a dashboard has the same name as one you have, choose:</p>
                <ul>
                  <li><strong>Replace</strong></li>
                  <li><strong>Keep both</strong></li>
                  <li><strong>Skip</strong></li>
                </ul>
                <p>When it's done, HOPS lists anything it can't bring across, so you know what to add by hand.</p>
              </div>
            </div>
          </div>
        </div>

        <div class="help-section">
          <h3>Fix problems</h3>

          <div class="feature-list">
            <div class="feature">
              <Icon icon="mdi:shield-key" width="24" />
              <div>
                <strong>Check database</strong>
                <p>Check database makes sure HOPS's database, your saved dashboards and pictures, and every backup aren't damaged. If something is wrong, it lists each problem and where to find it. Running the check doesn't change anything. It's on Settings › Database.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:image-off-outline" width="24" />
              <div>
                <strong>Pictures HOPS couldn't add</strong>
                <p>HOPS shows only pictures it holds itself. When a dashboard you import, a backup you restore, or your data from before an upgrade points at an icon or background on another website, HOPS adds its own copy; when it can't, a tile shows HOPS's plain icon, a folder or tab has no icon, and a background shows what's behind it. Settings › Database › <strong>Removed pictures</strong> lists each one with why and where it's used, and any picture of yours whose file was missing or couldn't be used. To put it back:</p>
                <ul>
                  <li>Add the picture with <strong>From address</strong> on Settings › Icons or Settings › Backgrounds.</li>
                  <li>Choose it in each place listed (<strong>Locate</strong> takes you there).</li>
                  <li>Delete the list when you're done.</li>
                </ul>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:text-box-search-outline" width="24" />
              <div>
                <strong>Logs</strong>
                <p>Settings › Logs shows what HOPS has been doing since it last started (up to the last 2,000 lines):</p>
                <ul>
                  <li>To see only problems, set <strong>Level</strong> to <strong>Warnings and errors</strong>.</li>
                  <li>When you ask for help, use <strong>Copy</strong>, <strong>Download text</strong> or <strong>Download JSON</strong>.</li>
                  <li>If you're chasing a fault, set Settings › Global settings › Server › <strong>How much HOPS writes to its log</strong> to Everything for a while (it writes much more), then back to Normal.</li>
                  <li>To keep your logs on your own log server as well, fill in Settings › Global settings › <strong>Send logs to a syslog server</strong>.</li>
                </ul>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:restart" width="24" />
              <div>
                <strong>Restart HOPS</strong>
                <p>Some settings, such as the port, apply only after a restart; they're marked <strong>Applies after restart</strong>. Until then HOPS keeps using the old value. Click <strong>Restart HOPS</strong> on Settings › Global settings; your dashboards aren't changed.</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:refresh" width="24" />
              <div>
                <strong>Start again</strong>
                <p>Settings › <strong>Factory reset</strong> deletes every dashboard, tab, folder and tile and puts back HOPS's starting dashboards. Your settings, icons, backgrounds and latest Discovery scan stay, and HOPS takes a safety backup first, so you can restore it from Settings › Backups. Which to choose:</p>
                <ul>
                  <li><strong>Factory reset</strong> to clear out your dashboards.</li>
                  <li><strong>Restore</strong> a backup to go back to how things were on a given day.</li>
                </ul>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:information-outline" width="24" />
              <div>
                <strong>What version am I on?</strong>
                <p>About HOPS ({ABOUT_BUTTON_WHERE}) shows this HOPS's version. When signed in, <strong>Check now</strong> asks GitHub whether there is a newer one, with a link to what's new and how to upgrade; a dot on ⓘ (or ☰) means there is. HOPS never checks by itself.</p>
              </div>
            </div>
          </div>
        </div>

        <div class="help-section">
          <h3>Who can see and change what</h3>

          <div class="feature-list">
            <div class="feature">
              <Icon icon="mdi:account-key-outline" width="24" />
              <div>
                <strong>Viewers and the admin</strong>
                <ul>
                  <li>Anyone who can open HOPS can see your dashboards, except one set to <strong>Admin only</strong> (Edit dashboard › Settings).</li>
                  <li>Changing anything needs the admin password.</li>
                  <li>A remote script tile runs only for someone signed in, unless you choose <strong>Anyone who can see this dashboard</strong> under <strong>Who can run it</strong> in its dialog.</li>
                </ul>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:monitor" width="24" />
              <div>
                <strong>A screen everyone can see</strong>
                <p>For a wall screen or a family tablet, untick Settings › Global settings › Look &amp; motion › <strong>Show the edit and Settings buttons to visitors</strong> for a tidier top bar. It only hides them: to sign in, go to your HOPS address followed by /settings, on a tablet or computer (you can't sign in on a phone).</p>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:shield-key" width="24" />
              <div>
                <strong>Your password</strong>
                <ul>
                  <li>Change it on Settings › Password; that signs you out on every other browser and device.</li>
                  <li>How long you stay signed in is set in Settings › Global settings › Sign-in &amp; security.</li>
                  <li>Forgotten it? On the sign-in window, open <strong>Forgot password?</strong>: it says what to run on the computer that runs HOPS.</li>
                </ul>
              </div>
            </div>
            <div class="feature">
              <Icon icon="mdi:cloud-off-outline" width="24" />
              <div>
                <strong>When the HOPS server is down</strong>
                <ul>
                  <li>Opened with https://, each browser keeps a copy of your dashboards and can still show them while the server is down.</li>
                  <li>Opened with http://, browsers keep no copy.</li>
                </ul>
                <p>About HOPS says whether this browser has one; while you're signed in it keeps none, so your settings stay private.</p>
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
    gap: 1rem;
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

  /* The entry's title on a line of its own; a bold word inside its text stays in the line. */
  .feature > div > strong {
    display: block;
    margin-bottom: 0.25rem;
    color: var(--text-primary);
  }

  .feature p strong,
  .feature li strong {
    color: var(--text-primary);
  }

  .feature p,
  .feature ul {
    margin: 0;
    font-size: var(--font-small);
    color: var(--text-secondary);
    line-height: 1.4;
  }

  /* An entry's options, one per bullet (owner, 2026-12-08), a little apart from the words around them. */
  .feature ul {
    padding-left: 1.25rem;
  }

  .feature p + ul,
  .feature ul + p,
  .feature p + p {
    margin-top: 0.4rem;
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
