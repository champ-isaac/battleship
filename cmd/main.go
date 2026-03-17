package main

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/champ-isaac/interview_proj_api/battleship"
	"golang.org/x/sync/errgroup"
)

var (
	size = 10 //game board size
)

// Input used to pass file name and commands in the file
type Input struct {
	Filename string
	Commands []string
}

// GameStatus used to pass file name, results of executing commands and game over boolean
type GameStatus struct {
	Filename string
	Results  []string
	GameOver bool
}

func main() {
	//open input files, scan each row of input file and build commands array
	//-> pass commands to update cell status on the board depends on commands
	//-> get game status results and write into the output file
	g, ctx := errgroup.WithContext(context.Background())

	//build concurrency pipeline
	// declare buffered channel to ensure not block I/O
	fileChan := make(chan Input, size)
	gameStatusChan := make(chan GameStatus, size)

	g.Go(func() error {
		defer close(fileChan)
		return readInputs(fileChan)
	})

	g.Go(func() error {
		defer close(gameStatusChan)
		return gameStart(ctx, fileChan, gameStatusChan)
	})
	g.Go(func() error {
		return exportOutputs(ctx, gameStatusChan)
	})

	if err := g.Wait(); err != nil {
		log.Println(err)
	}
}

func gameStart(ctx context.Context, fileChan <-chan Input, gameStatusChan chan<- GameStatus) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case file, ok := <-fileChan:
			if !ok {
				return nil
			}
			//TODO - Use FanIn and FanOut to improve the performance
			//new GameResult
			gameStatus := GameStatus{}
			gameStatus.Filename = file.Filename

			// for each input, generate the new game
			board := battleship.NewBoard(size)
			game := battleship.NewGame(board)

			for _, command := range file.Commands {
				if len(command) == 0 { //skip empty row content
					continue
				}
				if strings.HasPrefix(command, battleship.PlaceShipCommand) {
					restCommand := strings.TrimPrefix(command, battleship.PlaceShipCommand)
					result, _ := game.PlaceShipCommand(ctx, restCommand, size)
					//if err != nil {
					//	return err
					//}
					gameStatus.Results = append(gameStatus.Results, result)
				} else if strings.HasPrefix(command, battleship.FireCommand) {
					restCommand := strings.TrimPrefix(command, battleship.FireCommand)
					result, err := game.AttackCommand(ctx, restCommand, size)
					if err != nil {
						return err
					}
					gameStatus.Results = append(gameStatus.Results, result)
				} else {
					return fmt.Errorf("invalid command: %s", command)
				}
			}
			if game.AllShipSunk(ctx) {
				log.Println("All ship sunk and game over for input", file.Filename)
				gameStatus.Results = append(gameStatus.Results, "Game Over")
				gameStatus.GameOver = true
			} else {
				log.Println("Ships still exist for input", file.Filename)
			}
			// for debug
			game.ShowAllShips(ctx)

			select {
			case <-ctx.Done():
				return ctx.Err()
			case gameStatusChan <- gameStatus:
			}
		}
	}
}

func readInputs(fileChan chan<- Input) error {
	dir := "./inputs"
	//list files in the inputs folder
	files, err := os.ReadDir(dir)
	if err != nil {
		return err
	}

	var input Input

	for _, f := range files {
		input, err = readFile(dir, f.Name())
		if err != nil {
			return err
		}
		fileChan <- input
	}
	return nil
}

func readFile(dir, fileName string) (Input, error) {
	file, err := os.Open(filepath.Join(dir, fileName))
	if err != nil {
		return Input{}, err
	}
	defer func() {
		if err = file.Close(); err != nil {
			log.Println(err)
		}
	}()
	//initial Input struct
	input := Input{}
	input.Filename = fileName

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		input.Commands = append(input.Commands, scanner.Text())
	}
	if err = scanner.Err(); err != nil {
		return input, err
	}
	return input, nil
}

func exportOutputs(ctx context.Context, gameStatusChan <-chan GameStatus) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case status, ok := <-gameStatusChan:
			if !ok {
				return nil
			}
			//export output file
			if err := writeOutput(ctx, status); err != nil {
				return err
			}
			//log.Printf("%s exported\n", status.Filename)
		}
	}
}

func writeOutput(ctx context.Context, result GameStatus) error {
	dir := "./outputs"
	file, err := os.Create(filepath.Join(dir, fmt.Sprintf("%s_output_new", result.Filename)))
	if err != nil {
		return err
	}
	defer func() {
		if err = file.Close(); err != nil {
			log.Println(err)
		}
	}()
	for _, row := range result.Results {
		if _, err = file.WriteString(row + "\n"); err != nil {
			return err
		}
	}
	return nil
}
