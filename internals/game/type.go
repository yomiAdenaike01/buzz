package game

type messageType = string
type sentFrom = string
type dest = string

const (
	MessageCannotLeave            messageType = "CANNOT_LEAVE"
	MessageLatency                messageType = "LATENCY"
	MessageTypeUserJoined         messageType = "USER_JOINED"
	MessageGameCreatedSuccess     messageType = "GAME_CREATED_SUCCESS"
	MessageTypeGameStateChange    messageType = "GAME_STATE_CHANGED"
	MessageTypeGameAskQuestion    messageType = "ASK_QUESTION"
	MessageTypeBumpTimeout        messageType = "BUMP_GRACE_PERIOD"
	MessageGameConnectSuccess     messageType = "GAME_CONNECTED_SUCCESS"
	MessageGameCannotRemovePlayer messageType = "FAILED_TO_REMOVE_PLAYER"
	MessageGameWaitTillNextRound  messageType = "GAME_WAIT_TILL_NEXT_ROUND"
	MessageTypePlayerRemoved      messageType = "GAME_PLAYER_REMOVED"
	MessageTypeFailedToRemove     messageType = "FAILED_TO_REMOVE"
	MessageTypeQuestionComplete   messageType = "QUESTION_COMPLETE"
	MessageSubmitVote             messageType = "SUBMIT_VOTE"
	MessageStopGame               messageType = "STOP_GAME"
	MessagePauseGame              messageType = "PAUSE_GAME"
	MessageResumeGame             messageType = "RESUME_GAME"
	MessageTypeGameStart          messageType = "START_GAME"
	MessageTypeGameNextTurn       messageType = "NEXT_TURN"
	MessageTypeGameSkip           messageType = "SKIP_QUESTION"
	MessageTypeGameDisconnect     messageType = "DISCONNECT_PLAYER"
	MessageTypeAnswerQuestion     messageType = "ANSWER_QUESTION"
	MessageTypeLostConnection     messageType = "LOST_CONNECTION"
	MessageTypeTillNextRound      messageType = "COUNTDOWN_TO_NEXT_ROUND"
	MessageTypeGameEnd            messageType = "GAME_END"
	MessageTypeVoteResult         messageType = "VOTE_RESULT"
	MessageTypeQuestionResult     messageType = "QUESTION_RESULT"
	MessageTypeLeave              messageType = "LEAVE"
	MessageTypeOwnerChange        messageType = "OWNER_CHANGE"

	SentFromGame  sentFrom = "GAME"
	DestAll       dest     = "*"
	DestNotSender dest     = "NOT_SENDER"
)

type gameMessage struct {
	SentFrom    sentFrom    `json:"sent_from"`
	Dest        dest        `json:"dest"`
	MessageType messageType `json:"message_type"`
	Content     string      `json:"content"`
}
