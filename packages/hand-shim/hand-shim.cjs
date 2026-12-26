'use strict';
require('./mcp-latest.cjs')('hand-mcp').catch(err => { console.error(err.message); process.exitCode = 1; });
