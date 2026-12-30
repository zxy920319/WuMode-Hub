/* global Module */
Module.register('MMM-WuModeAgenda', {
  defaults: { refreshMs: 300000, limit: 3 },
  start() {
    this.events = [];
    this.poll = () => this.sendSocketNotification('WUMODE_READ');
    this.poll();
    this.timer = setInterval(this.poll, Math.max(60000, this.config.refreshMs));
  },
  suspend() { clearInterval(this.timer); },
  resume() {
    clearInterval(this.timer);
    this.poll();
    this.timer = setInterval(this.poll, Math.max(60000, this.config.refreshMs));
  },
  socketNotificationReceived(name, payload) {
    if (name !== 'WUMODE_ROWS') return;
    this.events = payload.events || [];
    this.failed = payload.failed;
    this.updateDom(0);
  },
  getDom() {
    const list = document.createElement('section');
    list.className = 'wumode-agenda small';
    const head = document.createElement('div');
    head.className = 'dimmed xsmall';
    head.textContent = this.failed ? '日程暂不可用' : '近期日程';
    list.append(head);
    for (const event of this.events.slice(0, Math.min(10, Math.max(1, this.config.limit)))) {
      const row = document.createElement('div');
      row.className = 'bright';
      row.textContent = event.when + ' · ' + event.title;
      list.append(row);
    }
    return list;
  }
});
