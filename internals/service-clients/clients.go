package serviceClients

import (
	"context"
	"log"
	"strconv"

	"github.com/google/uuid"
	"github.com/yomiAdenaike01/buzz-core/internals/config"
	"github.com/yomiAdenaike01/buzz-core/internals/question"
	"github.com/yomiAdenaike01/buzz-core/internals/store"
	"github.com/yomiAdenaike01/buzz-core/internals/utils"
)

type ServiceClients struct {
	Reddit       *RedditServiceClient
	Notification *NotificationClient
	Ai           *AIServiceClient
	Embed        EmbedClient
}

func (s *ServiceClients) BuildChallenges(ctx context.Context, store *store.Questions) {
	log.Println("[BuildChallenges]: Loading challenges from file")
	loaded := store.LoadRemoteChallengesFromFile()
	if loaded {
		return
	}
	log.Println("[BuildChallenges] Starting to build challenges from reddit")
	posts, err := s.Reddit.GetPopularSubredditPosts(ctx, "AmItheAsshole", 5)
	if err != nil {
		log.Printf("[BuildChallenges] Failed to load challenges err=%s", err.Error())
		return
	}

	summaries, errors := s.Ai.SummarisePosts(ctx, posts)
	for _, e := range errors {
		log.Printf("[BuildChallenges] Failed to summarise err=%s", e.Error())
	}
	if len(errors) > 0 {
		return
	}
	questions := make([]question.Question, 0, len(summaries))
	for _, summary := range summaries {
		questions = append(questions, question.New(question.Input{
			Id:           uuid.NewString(),
			Text:         summary.Text,
			Category:     "AITA",
			QuestionType: question.TypeAITA,
			MinPlayers:   question.DefaultMinPlayers,
			Metadata: utils.MustJSON(map[string]string{
				"Answer": strconv.FormatBool(summary.Result),
				"Url":    summary.Url,
			}),
		}))
	}

	store.SaveFetchedChallenges(questions)
}

func New(config config.AppConfig, store *store.Questions) *ServiceClients {
	clients := &ServiceClients{
		Reddit:       newRedditServiceClient(),
		Ai:           newAIServiceClient(config, store),
		Notification: newNotificationClient(),
		Embed:        NewEmbed(config.OLLAMA_URL, config.EMBED_MODEL),
	}
	return clients
}
