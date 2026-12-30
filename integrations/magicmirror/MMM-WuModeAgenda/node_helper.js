const NodeHelper = require('node_helper');
const fs = require('node:fs/promises');

module.exports = NodeHelper.create({
  async socketNotificationReceived(name) {
    if ((name !== 'WUMODE_READ') || this.loading) return;
    this.loading = true;
    try {
      const url = process.env.WUMODE_AGENDA_URL;
      const path = process.env.WUMODE_AGENDA_TOKEN_FILE;
      const endpoint = new URL(url);
      if (endpoint.protocol !== 'https:' || endpoint.username || endpoint.password ||
          endpoint.search || endpoint.hash || endpoint.pathname !== '/feeds/agenda') throw Error();
      const token = (await fs.readFile(path, 'utf8')).trim();
      if (!/^cal_[\w-]{43}$/.test(token)) throw Error();
      const result = await fetch(endpoint, {headers: {Authorization: 'Bearer '+token},
        redirect: 'error', signal: AbortSignal.timeout(10000)});
      if (!result.ok) throw Error();
      const data = await result.json();
      const now = new Date();
      const events = [];
      for (const item of data.events) {
        if (item.Status !== 'pending') continue;
        const day = new Intl.DateTimeFormat('sv-SE', {timeZone:item.Zone}).format(now);
        const start = new Date(item.Start);
        if (item.AllDay ? (item.End ? item.End <= day : item.Start < day) :
            new Date(item.End || item.Start) < now) continue;
        const when = item.AllDay ? item.Start : new Intl.DateTimeFormat('zh-CN',
          {timeZone:item.Zone,month:'short',day:'numeric',hour:'2-digit',minute:'2-digit',hourCycle:'h23'}).format(start);
        events.push({when, title:String(item.Title).slice(0,140)});
        if (events.length === 10) break;
      }
      this.sendSocketNotification('WUMODE_ROWS', {events});
    } catch {
      this.sendSocketNotification('WUMODE_ROWS', {failed:true,events:[]});
    } finally { this.loading = false; }
  }
});
