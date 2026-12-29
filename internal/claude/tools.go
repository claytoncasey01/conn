package claude

// A run that only reads denies these write tools by name: deny beats any permission rule.

// SlackRead are the Slack connector's tools that only read: nothing here can post, react or edit.
func SlackRead() []string {
	return connectorTools("Slack", []string{
		"slack_search_public_and_private", "slack_search_public", "slack_read_channel",
		"slack_read_thread", "slack_search_channels", "slack_read_user_profile",
		"slack_search_users",
	})
}

// SlackWrite are the Slack connector's tools that send, change or upload something.
func SlackWrite() []string {
	return connectorTools("Slack", []string{
		"slack_send_message", "slack_send_message_draft", "slack_schedule_message",
		"slack_add_reaction", "slack_create_canvas", "slack_update_canvas",
		"slack_create_conversation", "slack_create_list", "slack_add_list_record",
		"slack_update_list", "slack_update_list_record", "slack_get_file_upload_url",
		"slack_complete_file_upload",
	})
}

// OtherConnectorWrite are the other connectors' tools that create, change, share or delete.
func OtherConnectorWrite() []string {
	tools := connectorTools("Atlassian", []string{
		"addCommentToJiraIssue", "addWorklogToJiraIssue", "addTeamworkGraphContext",
		"createCompassComponent", "createCompassComponentRelationship",
		"createCompassCustomFieldDefinition", "createConfluenceFooterComment",
		"createConfluenceInlineComment", "createConfluencePage", "createIssueLink",
		"createJiraIssue", "editJiraIssue", "transitionJiraIssue", "updateConfluencePage",
	})
	tools = append(tools, connectorTools("Atlassian_MCP", []string{
		"addGraphContext", "addOrEditJiraIssueComment", "createConfluenceContent",
		"createJiraIssue", "editJiraIssue", "executeDestructive", "executeWrite",
		"transitionJiraIssue", "updateConfluenceContent",
	})...)
	tools = append(tools, connectorTools("Google_Drive", []string{
		"copy_file", "create_file", "share_file", "trash_file", "update_file",
	})...)

	return append(tools, connectorTools("Google_Docs", []string{"update_doc"})...)
}

func connectorTools(server string, names []string) []string {
	tools := make([]string, 0, len(names))
	for _, name := range names {
		tools = append(tools, claudeAIToolPrefix+server+"__"+name)
	}

	return tools
}
