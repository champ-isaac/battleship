package main

import (
	"context"
	"log"

	"github.com/champ-isaac/interview_proj_api/battleship"
	"golang.org/x/sync/errgroup"
)

func main() {
	//create game board by size
	//open input files and scan each row -> update cell status on the board depends on each row -> continue or game over and output sequential results
	g, ctx := errgroup.WithContext(context.Background())

	board := battleship.NewBoard(10)
	game := battleship.NewGame(board)

	//output channel for each row of inputs
	outputChan := make(chan string)
	resultChan := make(chan string)

	g.Go(func() error {
		defer close(outputChan)
		return readInputs(ctx, outputChan)
	})
	g.Go(func() error {
		defer close(resultChan)
		return UpdateBoard(ctx, game, outputChan, resultChan)
	})
	g.Go(func() error {
		return OutputResult(ctx, game, resultChan)
	})

	if err := g.Wait(); err != nil {
		log.Println(err)
	}
}

func OutputResult(ctx context.Context, game *battleship.Game, resultChan chan string) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case result, ok := <-resultChan:
			if !ok {
				return nil
			}
			log.Println(result)
		}
	}
}

func UpdateBoard(ctx context.Context, game *battleship.Game, outputChan chan string, resultChan chan string) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case output, ok := <-outputChan:
			if !ok {
				return nil
			}
			//process the output and update the board status of game
			resultChan <- output
		}
	}
}

func readInputs(ctx context.Context, outputChan chan<- string) error {
	var row string
	//open file
	for { //iterate content row by row
		select {
		case <-ctx.Done():
			return ctx.Err()
		case outputChan <- row:
		}
	}
}
