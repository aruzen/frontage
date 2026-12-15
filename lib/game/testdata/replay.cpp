#include "frontage-game.h"

#include <cassert>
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
    if (argc != 2) {
        return 1;
    }
    assert(FrontageGameAPIVersion() == 2);
    char invalid_mode[] = "invalid";
    assert(FrontageCreateGame(invalid_mode, 42) == 0);
    const auto game = FrontageCreateGame(argv[1], 42);
    assert(game != 0);
    std::cout << take_response(FrontageGetGameState(game)) << '\n';
    std::string command;
    while (std::getline(std::cin, command)) {
        std::cout << take_response(FrontageApplyGameCommand(game, command.data())) << '\n';
    }
    const auto closed_result = FrontageCloseGame(game);
    assert(closed_result == 0);
    assert(FrontageCloseGame(game) == -1);
    const auto closed = take_response(FrontageGetGameState(game));
    assert(closed.find("\"ok\":false") != std::string::npos);
    assert(closed.find("\"state\":null") != std::string::npos);
    FrontageFreeString(nullptr);
}
