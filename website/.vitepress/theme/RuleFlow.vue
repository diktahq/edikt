<template>
  <figure class="rule-flow" aria-label="How Edikt handles a rule about logging access tokens">
    <div class="source">
      <span class="label">Example invariant · INV-001</span>
      <strong>“Logs must never contain access tokens.”</strong>
    </div>
    <div class="paths">
      <section>
        <div class="caption"><span>01</span>Extraction</div>
        <div class="step"><b>Read the decision</b>Identify the obligation and the sentence that states it.</div>
        <div class="step"><b>Save the rule</b>Store the directive and its source excerpt in a sidecar.</div>
        <div class="sample"><span>INV-001.R1</span>Must never log access tokens</div>
      </section>
      <section>
        <div class="caption"><span>02</span>Delivery</div>
        <div class="step"><b>Compile the rules</b>Put this rule in the security topic for the paths it covers.</div>
        <div class="step"><b>Load the guidance</b>The agent sees the rule while editing a matching file.</div>
        <div class="sample"><span>auth/login.go</span>Log the result. Omit the token.</div>
      </section>
    </div>
    <figcaption>
      <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" aria-hidden="true"><circle cx="10" cy="10" r="6.8"/><path d="M15 15l6 6M7 10l2 2 4-4"/></svg>
      <div><b>Review the change</b>If the code still logs a token, the reviewer can cite the rule and point to the offending line.</div>
    </figcaption>
  </figure>
</template>

<style scoped>
.rule-flow {
  --ink: #0f766e;
  --tint: #eef9f7;
  --edge: var(--vp-c-divider);
  container-type: inline-size;
  margin: 28px 0;
  border: 1px solid var(--edge);
  border-radius: 6px;
  overflow: hidden;
  color: var(--vp-c-text-2);
  background: var(--vp-c-bg);
  font-size: 15px;
  line-height: 1.5;
}
html.dark .rule-flow { --ink: #5eead4; --tint: #102a35; }
.source { padding: 20px 24px; background: var(--vp-c-bg-soft); border-bottom: 1px solid var(--edge); }
.label, .caption span, .sample span {
  font: 600 12px/1.5 var(--vp-font-family-mono);
  letter-spacing: .04em;
  color: var(--ink);
}
.label { text-transform: uppercase; }
.source strong { display: block; margin-top: 6px; color: var(--vp-c-text-1); font: 600 21px/1.35 'Space Grotesk', sans-serif; }
.paths { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); }
section { padding: 22px 24px; display: flex; flex-direction: column; }
section + section { border-left: 1px solid var(--edge); }
.caption { color: var(--vp-c-text-1); font: 600 20px/1.4 'Space Grotesk', sans-serif; display: flex; align-items: center; gap: 10px; margin-bottom: 18px; }
.caption span { background: var(--tint); padding: 3px 7px; border-radius: 4px; }
.step { position: relative; padding: 0 0 18px 20px; }
.step::before { content: ''; position: absolute; top: 7px; left: 0; width: 7px; height: 7px; border-radius: 50%; background: var(--ink); }
.step::after { content: ''; position: absolute; left: 3px; top: 18px; bottom: -3px; border-left: 1px solid var(--edge); }
.rule-flow b { color: var(--vp-c-text-1); display: block; margin-bottom: 3px; font-size: 16px; }
.sample { margin-top: auto; padding: 11px 14px; border: 1px solid var(--edge); border-radius: 5px; font-size: 14px; }
.sample span { display: block; margin-bottom: 3px; }
figcaption { display: flex; gap: 14px; padding: 18px 24px; background: var(--tint); border-top: 1px solid var(--edge); }
figcaption svg { width: 23px; height: 23px; color: var(--ink); flex: none; }
@container (max-width: 555px) {
  .paths { grid-template-columns: 1fr; }
  section + section { border-left: 0; border-top: 1px solid var(--edge); }
  .source, section, figcaption { padding: 18px; }
  .source strong { font-size: 19px; }
}
</style>
