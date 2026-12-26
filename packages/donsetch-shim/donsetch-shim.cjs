'use strict';
require('./mcp-latest.cjs')('donsetch').catch(err => { console.error(err.message); process.exitCode = 1; });
