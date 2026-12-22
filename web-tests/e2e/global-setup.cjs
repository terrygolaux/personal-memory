'use strict';
// Ouvre une session sur le harnais local avec le ticket privé écrit au démarrage.
const fs = require('node:fs');
const { chromium } = require('@playwright/test');

module.exports = async () => {
  const metadata = JSON.parse(fs.readFileSync(process.env.WEB_E2E_METADATA, 'utf8'));
  const browser = await chromium.launch();
  try {
    const context = await browser.newContext();
    const page = await context.newPage();
    await page.goto(metadata.url);
    await page.waitForURL(/\/graph\/$/);
    await context.storageState({ path: process.env.WEB_E2E_STATE });
  } finally {
    await browser.close();
  }
};
