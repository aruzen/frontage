#include "frontage-game.h"

#include <cassert>
#include <fstream>
#include <iostream>
#include <string>

static std::string take_response(char* response)
{
    assert(response != nullptr);
    std::string result(response);
    FrontageFreeString(response);
    return result;
}

int main(int argc, char** argv)
{
    if (argc != 3) {
        return 1;
    }
    assert(FrontageGameAPIVersion() == 2);
    char invalid_mode[] = "invalid";
    assert(FrontageCreateGame(invalid_mode, 42) == 0);
    const auto game = FrontageCreateGame(argv[1], 42);
    assert(game != 0);
    assert(FrontageGetGameReplay(game) == nullptr);
    if (FrontageStartGameReplay(game) != 0) {
        return 1;
    }
    std::cout << take_response(FrontageGetGameState(game)) << '\n';
    std::string command;
    while (std::getline(std::cin, command)) {
        std::cout << take_response(FrontageApplyGameCommand(game, command.data())) << '\n';
    }
    if (FrontageStartGameReplay(game) != 0) {
        return 1;
    }
    std::ofstream recording(argv[2], std::ios::binary);
    recording << take_response(FrontageGetGameReplay(game));
    recording.close();
    if (!recording) {
        return 1;
    }
    const auto closed_result = FrontageCloseGame(game);
    assert(closed_result == 0);
    assert(FrontageCloseGame(game) == -1);
    assert(FrontageGetGameReplay(game) == nullptr);
    assert(FrontageStartGameReplay(game) == -1);
    const auto closed = take_response(FrontageGetGameState(game));
    assert(closed.find("\"ok\":false") != std::string::npos);
    assert(closed.find("\"state\":null") != std::string::npos);
    FrontageFreeString(nullptr);
}
