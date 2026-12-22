'use strict';
// Charge un module de l’interface tel qu’il est servi au navigateur.
const path = require('node:path');
const assets = path.resolve(__dirname, '../../internal/server/web/assets');
module.exports = name => require(path.join(assets, name));
