//go:build qa_visible_for_blackbox

package main

// approvalContentProtection is disabled ONLY in ephemeral non-shippable QA builds tagged with
// qa_visible_for_blackbox so external black-box vision tests can inspect the approval panel.
const approvalContentProtection = false
