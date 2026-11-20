import * as http from 'node:http';
import type { AddressInfo } from 'node:net';

// Sites from a file (Task 104): fixture web sites on loopback only (127.0.0.1 counts as "yours",
// and netguard allows it), never a real site. Each site is its own server on its own port, with a
// titled main page. Written after siteIconSite.ts (Task 89, deleted in Task 100), whose loopback
// server it follows.

export interface FixtureSites {
  /** Each site's address, http://127.0.0.1:<port>, in the order of `titles`. */
  bases: string[];
  close(): Promise<void>;
}

export async function startSites(titles: string[]): Promise<FixtureSites> {
  const servers: http.Server[] = [];
  const bases: string[] = [];
  for (const title of titles) {
    const server = http.createServer((req, res) => {
      if (req.url === '/') {
        res.writeHead(200, { 'Content-Type': 'text/html' });
        res.end(`<html><head><title>${title}</title></head><body>fixture</body></html>`);
        return;
      }
      res.writeHead(404);
      res.end();
    });
    await new Promise<void>((ok) => server.listen(0, '127.0.0.1', ok));
    servers.push(server);
    bases.push(`http://127.0.0.1:${(server.address() as AddressInfo).port}`);
  }
  return {
    bases,
    close: async () => {
      await Promise.all(servers.map((s) => new Promise<void>((ok) => s.close(() => ok()))));
    },
  };
}
